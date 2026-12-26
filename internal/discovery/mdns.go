// Package discovery advertises and discovers FlitzDrop peers using mDNS.
package discovery

import (
	"fmt"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/mdns"

	"flitzdrop/internal/config"
)

const (
	// ServiceName is the DNS-SD service type used by FlitzDrop.
	ServiceName = "_flitzdrop._tcp"
	// ServiceDomain is the mDNS domain used for local network discovery.
	ServiceDomain = "local."
	// QueryService is the fully qualified service name queried by clients.
	QueryService = ServiceName + ".local"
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

// Broadcaster advertises this device on the local network via mDNS.
type Broadcaster struct {
	server *mdns.Server
	key    string
}

var (
	activeBroadcastsMu sync.Mutex
	activeBroadcasts   = make(map[string]int)
)

// StartBroadcast advertises a FlitzDrop device with the given nickname and
// HTTP port on the local network using the _flitzdrop._tcp mDNS service.
func StartBroadcast(deviceName string, port int) (*Broadcaster, error) {
	deviceName = strings.TrimSpace(deviceName)
	if deviceName == "" {
		return nil, fmt.Errorf("device nickname cannot be empty")
	}
	if port <= 0 || port > 65535 {
		return nil, fmt.Errorf("invalid HTTP port %d", port)
	}

	hostName, err := os.Hostname()
	if err != nil || strings.TrimSpace(hostName) == "" {
		hostName = "flitzdrop"
	}
	hostName = sanitizeHostLabel(hostName) + ".local."

	service, err := mdns.NewMDNSService(
		deviceName,
		ServiceName,
		ServiceDomain,
		hostName,
		port,
		localIPs(),
		[]string{"app=flitzdrop", "name=" + deviceName},
	)
	if err != nil {
		return nil, fmt.Errorf("create mDNS service: %w", err)
	}

	server, err := mdns.NewServer(&mdns.Config{Zone: service})
	if err != nil {
		return nil, fmt.Errorf("start mDNS server: %w", err)
	}

	key := broadcastKey(deviceName, port)
	activeBroadcastsMu.Lock()
	activeBroadcasts[key]++
	activeBroadcastsMu.Unlock()

	return &Broadcaster{server: server, key: key}, nil
}

// Shutdown stops advertising this device on the local network.
func (b *Broadcaster) Shutdown() {
	if b == nil {
		return
	}
	if b.server != nil {
		b.server.Shutdown()
		b.server = nil
	}
	if b.key != "" {
		activeBroadcastsMu.Lock()
		if activeBroadcasts[b.key] > 0 {
			activeBroadcasts[b.key]--
			if activeBroadcasts[b.key] == 0 {
				delete(activeBroadcasts, b.key)
			}
		}
		activeBroadcastsMu.Unlock()
		b.key = ""
	}
}

// DiscoverPeers scans the local network for FlitzDrop devices and returns
// active peers, excluding the local machine itself.
func DiscoverPeers(timeout time.Duration) ([]Peer, error) {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}

	entries := make(chan *mdns.ServiceEntry, 128)
	params := mdns.DefaultParams(ServiceName)
	params.Domain = "local"
	params.Timeout = timeout
	params.Entries = entries

	if err := mdns.Query(params); err != nil {
		return nil, fmt.Errorf("query mDNS service: %w", err)
	}
	close(entries)

	localName := ""
	if cfg, err := config.LoadExisting(); err == nil {
		localName = strings.TrimSpace(cfg.Nickname)
	}

	peers := make([]Peer, 0, len(entries))
	seen := make(map[string]struct{}, len(entries))
	for service := range entries {
		if service == nil || service.Port <= 0 {
			continue
		}

		name := serviceEntryName(service)
		if name == "" {
			continue
		}
		if localName != "" && strings.EqualFold(name, localName) {
			continue
		}
		if isActiveLocalBroadcast(name, service.Port) {
			continue
		}

		ip := serviceEntryIP(service)
		if ip == "" {
			continue
		}

		key := strings.ToLower(name) + "\x00" + ip + "\x00" + strconv.Itoa(service.Port)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}

		peers = append(peers, Peer{
			Name: name,
			IP:   ip,
			Port: service.Port,
		})
	}

	sort.Slice(peers, func(i, j int) bool {
		if peers[i].Name != peers[j].Name {
			return strings.ToLower(peers[i].Name) < strings.ToLower(peers[j].Name)
		}
		if peers[i].IP != peers[j].IP {
			return peers[i].IP < peers[j].IP
		}
		return peers[i].Port < peers[j].Port
	})

	return peers, nil
}

func broadcastKey(name string, port int) string {
	return strings.ToLower(strings.TrimSpace(name)) + "\x00" + strconv.Itoa(port)
}

func isActiveLocalBroadcast(name string, port int) bool {
	activeBroadcastsMu.Lock()
	defer activeBroadcastsMu.Unlock()
	return activeBroadcasts[broadcastKey(name, port)] > 0
}

func serviceEntryName(entry *mdns.ServiceEntry) string {
	for _, field := range entry.InfoFields {
		if strings.HasPrefix(field, "name=") {
			if name := strings.TrimSpace(strings.TrimPrefix(field, "name=")); name != "" {
				return name
			}
		}
	}

	name := strings.TrimSuffix(strings.TrimSpace(entry.Name), ".")
	suffix := "." + QueryService
	if len(name) > len(suffix) && strings.EqualFold(name[len(name)-len(suffix):], suffix) {
		name = name[:len(name)-len(suffix)]
	}
	return strings.TrimSpace(name)
}

func serviceEntryIP(entry *mdns.ServiceEntry) string {
	if ip4 := entry.AddrV4.To4(); ip4 != nil && !ip4.IsUnspecified() {
		return ip4.String()
	}
	if entry.AddrV6IPAddr != nil && entry.AddrV6IPAddr.IP != nil && !entry.AddrV6IPAddr.IP.IsUnspecified() {
		return entry.AddrV6IPAddr.String()
	}
	if ip6 := entry.AddrV6.To16(); ip6 != nil && !ip6.IsUnspecified() {
		return ip6.String()
	}
	if entry.Addr != nil && !entry.Addr.IsUnspecified() {
		return entry.Addr.String()
	}
	return ""
}

func localIPs() []net.IP {
	addrs, err := net.InterfaceAddrs()
	if err == nil {
		ips := make([]net.IP, 0, len(addrs))
		seen := make(map[string]struct{}, len(addrs))
		for _, addr := range addrs {
			var ip net.IP
			switch value := addr.(type) {
			case *net.IPNet:
				ip = value.IP
			case *net.IPAddr:
				ip = value.IP
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsUnspecified() || ip4.IsMulticast() {
				continue
			}
			key := ip4.String()
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			ips = append(ips, ip4)
		}
		if len(ips) > 0 {
			return ips
		}
	}

	// Keep the service valid even when no LAN interface is available.
	return []net.IP{net.IPv4(127, 0, 0, 1)}
}

func sanitizeHostLabel(hostname string) string {
	hostname = strings.ToLower(strings.TrimSpace(hostname))
	var builder strings.Builder
	lastDash := false
	for _, r := range hostname {
		valid := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if valid {
			builder.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && builder.Len() > 0 {
			builder.WriteByte('-')
			lastDash = true
		}
	}

	label := strings.Trim(builder.String(), "-")
	if len(label) > 63 {
		label = strings.Trim(label[:63], "-")
	}
	if label == "" {
		return "flitzdrop"
	}
	return label
}
