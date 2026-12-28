// Package discovery finds FlitzDrop peers on the local network using a fast
// concurrent TCP scan. It does not open any UDP sockets.
package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"flitzdrop/internal/security"
)

const (
	// DefaultPort is the TCP port FlitzDrop receivers listen on and the port
	// scanned during local subnet peer discovery.
	DefaultPort = 8099
	// InfoPath is the lightweight HTTP endpoint exposing a peer's nickname and
	// transfer port as clean JSON.
	InfoPath = "/info"
	// DialTimeout is the TCP connect timeout used for each address during the
	// parallel HTTP /info scan.
	DialTimeout = 800 * time.Millisecond
)

const (
	defaultDiscoveryTimeout = 5 * time.Second
	// DefaultTimeout is the default duration of one single-pass peer scan.
	DefaultTimeout  = defaultDiscoveryTimeout
	responseTimeout = 800 * time.Millisecond
	// maxConcurrentScans keeps local subnet discovery gentle on routers,
	// firewalls and antivirus heuristics.
	maxConcurrentScans = 25
	maxInfoBody        = 64 << 10
)

// Peer represents a FlitzDrop device discovered on the local network.
type Peer struct {
	Name        string `json:"name"`
	IP          string `json:"ip"`
	Port        int    `json:"port"`
	DeviceID    string `json:"device_id,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// Address returns the peer's HTTPS address in host:port form.
func (p Peer) Address() string {
	return net.JoinHostPort(p.IP, strconv.Itoa(p.Port))
}

// DisplayLabel returns the human-readable label shown in pickers and lists.
func (p Peer) DisplayLabel() string {
	return fmt.Sprintf("%s (%s)", p.Name, p.IP)
}

// Info is the JSON payload returned by GET /info.
type Info struct {
	Nickname    string `json:"nickname"`
	Port        int    `json:"port"`
	DeviceID    string `json:"device_id,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

type scanTarget struct {
	ip   string
	port int
}

// DiscoverPeers scans the local /24 subnet(s) for FlitzDrop devices on the
// discovery port and returns active peers, excluding this machine.
func DiscoverPeers(timeout time.Duration) ([]Peer, error) {
	if timeout <= 0 {
		timeout = defaultDiscoveryTimeout
	}

	targets, localIPs := scanTargets(DefaultPort)
	if len(targets) == 0 {
		return []Peer{}, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	transport := &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   DialTimeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     false,
		DisableKeepAlives:     true,
		ResponseHeaderTimeout: responseTimeout,
		TLSHandshakeTimeout:   DialTimeout,
		TLSClientConfig:       security.DiscoveryTLSConfig(),
	}
	client := &http.Client{Transport: transport}
	defer client.CloseIdleConnections()

	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		sem   = make(chan struct{}, maxConcurrentScans)
		peers = make([]Peer, 0, 8)
	)

	for _, target := range targets {
		if _, isLocal := localIPs[target.ip]; isLocal {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(target scanTarget) {
			defer wg.Done()
			defer func() { <-sem }()
			peer, ok := queryPeer(ctx, client, target.ip, target.port)
			if !ok {
				return
			}
			mu.Lock()
			peers = append(peers, peer)
			mu.Unlock()
		}(target)
	}
	wg.Wait()

	sort.Slice(peers, func(i, j int) bool {
		if !strings.EqualFold(peers[i].Name, peers[j].Name) {
			return strings.ToLower(peers[i].Name) < strings.ToLower(peers[j].Name)
		}
		if peers[i].IP != peers[j].IP {
			return peers[i].IP < peers[j].IP
		}
		return peers[i].Port < peers[j].Port
	})
	return peers, nil
}

func queryPeer(parent context.Context, client *http.Client, ip string, port int) (Peer, bool) {
	ctx, cancel := context.WithTimeout(parent, DialTimeout+responseTimeout)
	defer cancel()

	endpoint := "https://" + net.JoinHostPort(ip, strconv.Itoa(port)) + InfoPath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Peer{}, false
	}

	resp, err := client.Do(req)
	if err != nil {
		return Peer{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		return Peer{}, false
	}

	var info Info
	decoder := json.NewDecoder(io.LimitReader(resp.Body, maxInfoBody))
	if err := decoder.Decode(&info); err != nil {
		return Peer{}, false
	}

	name := strings.TrimSpace(info.Nickname)
	if name == "" {
		return Peer{}, false
	}
	peerPort := info.Port
	if peerPort <= 0 || peerPort > 65535 {
		peerPort = port
	}

	deviceID, fingerprint := peerCertificate(resp)
	if deviceID == "" {
		return Peer{}, false
	}
	if advertised := strings.TrimSpace(info.DeviceID); advertised != "" && advertised != deviceID {
		return Peer{}, false
	}
	if advertised := strings.TrimSpace(info.Fingerprint); advertised != "" && !security.EqualFingerprint(advertised, fingerprint) {
		return Peer{}, false
	}

	return Peer{
		Name:        name,
		IP:          ip,
		Port:        peerPort,
		DeviceID:    deviceID,
		Fingerprint: fingerprint,
	}, true
}

func peerCertificate(resp *http.Response) (string, string) {
	if resp == nil || resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 {
		return "", ""
	}
	cert := resp.TLS.PeerCertificates[0]
	return strings.TrimSpace(cert.Subject.CommonName), security.Fingerprint(cert)
}

// LocalIPv4Addresses returns this machine's non-loopback IPv4 LAN addresses
// ordered with common private ranges first.
func LocalIPv4Addresses() []string {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	seen := make(map[string]struct{})
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ip := ipv4FromAddr(addr)
			if ip == nil || !isScannableIPv4(ip) {
				continue
			}
			seen[ip.String()] = struct{}{}
		}
	}
	addresses := make([]string, 0, len(seen))
	for ip := range seen {
		addresses = append(addresses, ip)
	}
	sort.Slice(addresses, func(i, j int) bool {
		left, right := net.ParseIP(addresses[i]).To4(), net.ParseIP(addresses[j]).To4()
		if left == nil || right == nil {
			return addresses[i] < addresses[j]
		}
		lp, rp := subnetPriority(left), subnetPriority(right)
		if lp != rp {
			return lp < rp
		}
		for index := 0; index < 4; index++ {
			if left[index] != right[index] {
				return left[index] < right[index]
			}
		}
		return false
	})
	return addresses
}

// scanTargets returns every host address (1-254) in the /24 subnet
// containing each local IPv4 LAN address, along with the set of local
// addresses that should be excluded from the results. Virtual adapters are
// skipped and physical Wi-Fi/LAN subnets are ordered first.
func scanTargets(port int) ([]scanTarget, map[string]struct{}) {
	local := make(map[string]struct{})
	subnetPriorities := make(map[[3]byte]int)

	if interfaces, err := net.Interfaces(); err == nil {
		for _, iface := range interfaces {
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			virtual := isVirtualInterface(iface.Name)
			for _, addr := range addrs {
				ip4 := ipv4FromAddr(addr)
				if ip4 == nil {
					continue
				}
				local[ip4.String()] = struct{}{}

				if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagPointToPoint != 0 || virtual {
					continue
				}
				if !isScannableIPv4(ip4) {
					continue
				}
				prefix := [3]byte{ip4[0], ip4[1], ip4[2]}
				priority := subnetPriority(ip4)
				if existing, ok := subnetPriorities[prefix]; !ok || priority < existing {
					subnetPriorities[prefix] = priority
				}
			}
		}
	} else if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, addr := range addrs {
			ip4 := ipv4FromAddr(addr)
			if ip4 == nil {
				continue
			}
			local[ip4.String()] = struct{}{}
			if !isScannableIPv4(ip4) {
				continue
			}
			prefix := [3]byte{ip4[0], ip4[1], ip4[2]}
			priority := subnetPriority(ip4)
			if existing, ok := subnetPriorities[prefix]; !ok || priority < existing {
				subnetPriorities[prefix] = priority
			}
		}
	}

	type subnet struct {
		prefix   [3]byte
		priority int
	}
	ordered := make([]subnet, 0, len(subnetPriorities))
	for prefix, priority := range subnetPriorities {
		ordered = append(ordered, subnet{prefix: prefix, priority: priority})
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].priority != ordered[j].priority {
			return ordered[i].priority < ordered[j].priority
		}
		for k := 0; k < 3; k++ {
			if ordered[i].prefix[k] != ordered[j].prefix[k] {
				return ordered[i].prefix[k] < ordered[j].prefix[k]
			}
		}
		return false
	})

	targets := make([]scanTarget, 0, len(ordered)*254)
	for _, subnet := range ordered {
		for host := 1; host <= 254; host++ {
			ip := net.IPv4(subnet.prefix[0], subnet.prefix[1], subnet.prefix[2], byte(host))
			targets = append(targets, scanTarget{ip: ip.String(), port: port})
		}
	}
	return targets, local
}

func ipv4FromAddr(addr net.Addr) net.IP {
	var ip net.IP
	switch value := addr.(type) {
	case *net.IPNet:
		ip = value.IP
	case *net.IPAddr:
		ip = value.IP
	default:
		return nil
	}
	return ip.To4()
}

func isVirtualInterface(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return false
	}
	virtualTokens := []string{
		"wsl",
		"hyper-v",
		"vethernet",
		"docker",
		"vmware",
		"vmnet",
		"virtualbox",
		"vbox",
		"host-only",
		"virtual",
		"loopback",
		"tailscale",
		"zerotier",
		"hamachi",
		"wireguard",
		"wintun",
		"openvpn",
		"tap-windows",
		"npcap",
		"bluetooth",
		"pseudo",
		"tunnel",
		"ipsec",
		"virbr",
		"veth",
		"podman",
		"bridge",
	}
	for _, token := range virtualTokens {
		if strings.Contains(lower, token) {
			return true
		}
	}
	// Short prefixes for Unix-style virtual/VPN adapters.
	for _, prefix := range []string{"br-", "tun", "tap", "utun"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func isScannableIPv4(ip net.IP) bool {
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	if ip4.IsLoopback() || ip4.IsUnspecified() || ip4.IsMulticast() || ip4.IsLinkLocalUnicast() {
		return false
	}
	// 172.16.0.0/12 is overwhelmingly used by WSL, Hyper-V, Docker, and
	// other virtual adapters on Windows; skip it to avoid stalled scans.
	if ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31 {
		return false
	}
	return true
}

func subnetPriority(ip net.IP) int {
	ip4 := ip.To4()
	if ip4 == nil {
		return 3
	}
	switch ip4[0] {
	case 192:
		if ip4[1] == 168 {
			return 0
		}
	case 10:
		return 1
	}
	return 2
}
