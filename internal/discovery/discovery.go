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
)

const (
	// DefaultPort is the TCP port FlitzDrop receivers listen on and the port
	// scanned during local subnet peer discovery.
	DefaultPort = 8099
	// InfoPath is the lightweight HTTP endpoint exposing a peer's nickname and
	// transfer port as clean JSON.
	InfoPath = "/info"
	// DialTimeout is the TCP connect timeout used for each address during the
	// parallel subnet scan.
	DialTimeout = 150 * time.Millisecond
)

const (
	defaultDiscoveryTimeout = 3 * time.Second
	responseTimeout         = 500 * time.Millisecond
	maxInfoBody             = 64 << 10
)

// Peer represents a FlitzDrop device discovered on the local network.
type Peer struct {
	Name string `json:"name"`
	IP   string `json:"ip"`
	Port int    `json:"port"`
}

// Address returns the peer's HTTP address in host:port form.
func (p Peer) Address() string {
	return net.JoinHostPort(p.IP, strconv.Itoa(p.Port))
}

// DisplayLabel returns the human-readable label shown in pickers and lists.
func (p Peer) DisplayLabel() string {
	return fmt.Sprintf("%s (%s)", p.Name, p.IP)
}

// Info is the JSON payload returned by GET /info.
type Info struct {
	Nickname string `json:"nickname"`
	Port     int    `json:"port"`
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
	}
	client := &http.Client{Transport: transport}
	defer client.CloseIdleConnections()

	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		peers = make([]Peer, 0, 8)
	)

	for _, target := range targets {
		wg.Add(1)
		go func(target scanTarget) {
			defer wg.Done()
			if _, isLocal := localIPs[target.ip]; isLocal {
				return
			}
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

	endpoint := "http://" + net.JoinHostPort(ip, strconv.Itoa(port)) + InfoPath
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

	return Peer{Name: name, IP: ip, Port: peerPort}, true
}

// scanTargets returns every host address (1-254) in the /24 subnet
// containing each local IPv4 LAN address, along with the set of local
// addresses that should be excluded from the results.
func scanTargets(port int) ([]scanTarget, map[string]struct{}) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, nil
	}

	local := make(map[string]struct{})
	subnets := make(map[[3]byte]struct{})

	for _, addr := range addrs {
		var ip net.IP
		switch value := addr.(type) {
		case *net.IPNet:
			ip = value.IP
		case *net.IPAddr:
			ip = value.IP
		}
		ip4 := ip.To4()
		if ip4 == nil {
			continue
		}
		local[ip4.String()] = struct{}{}
		if ip4.IsLoopback() || ip4.IsUnspecified() || ip4.IsMulticast() || ip4.IsLinkLocalUnicast() {
			continue
		}
		subnets[[3]byte{ip4[0], ip4[1], ip4[2]}] = struct{}{}
	}

	targets := make([]scanTarget, 0, len(subnets)*254)
	for subnet := range subnets {
		for host := 1; host <= 254; host++ {
			ip := net.IPv4(subnet[0], subnet[1], subnet[2], byte(host))
			targets = append(targets, scanTarget{ip: ip.String(), port: port})
		}
	}
	return targets, local
}
