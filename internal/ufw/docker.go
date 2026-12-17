package ufw

import (
	"net/netip"
	"strings"
)

// PublishedPort is a container port published on a non-loopback address:
// Docker writes its own iptables rules for it, so UFW does not filter it.
type PublishedPort struct {
	Container string
	HostIP    string // "0.0.0.0", "::", "203.0.113.5", …
	HostPort  string
	Target    string // container port and protocol, e.g. "80/tcp"
}

// maxDockerLines bounds how many containers are parsed (anti-DoS).
const maxDockerLines = 1000

// ParseDockerPS reads `docker ps --format '{{.Names}}\t{{.Ports}}'` and keeps
// only the ports reachable from outside the host.
func ParseDockerPS(out string) []PublishedPort {
	var res []PublishedPort
	lines := strings.Split(out, "\n")
	if len(lines) > maxDockerLines {
		lines = lines[:maxDockerLines]
	}
	for _, l := range lines {
		name, ports, ok := strings.Cut(strings.TrimRight(l, "\r"), "\t")
		if !ok || name == "" {
			continue
		}
		for _, p := range strings.Split(ports, ",") {
			p = strings.TrimSpace(p)
			host, target, ok := strings.Cut(p, "->")
			if !ok {
				continue // exposed only, not published
			}
			i := strings.LastIndex(host, ":")
			if i < 0 {
				continue
			}
			ip, port := host[:i], host[i+1:]
			ip = strings.TrimSuffix(strings.TrimPrefix(ip, "["), "]")
			if ip == "" {
				ip = "0.0.0.0"
			}
			if a, err := netip.ParseAddr(ip); err == nil && a.Unmap().IsLoopback() {
				continue
			}
			res = append(res, PublishedPort{Container: name, HostIP: ip, HostPort: port, Target: target})
		}
	}
	return res
}
