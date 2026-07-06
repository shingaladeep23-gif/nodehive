package virtshim

import (
	"reflect"
	"testing"
)

// TestStaleLeaseMACs guards the GPU-slot-reuse fix: identify a prior instance's
// lingering lease on a reserved IP (held by a MAC other than the new VM's), so
// CREATE can release it before the new VM requests DHCP.
func TestStaleLeaseMACs(t *testing.T) {
	leases := `` +
		" Expiry Time           MAC address         Protocol   IP address           Hostname     Client ID\n" +
		"------------------------------------------------------------------------------------------------\n" +
		" 2026-06-13 20:30:48   52:54:00:49:14:68   ipv4       192.168.122.100/24   nh-019ec273  ff:aa\n" +
		" 2026-06-13 20:35:48   52:54:00:dd:00:fd   ipv4       192.168.122.168/24   nh-019ec27c  ff:bb\n"

	// .100 is leased by 49:14:68; the new VM is aa:bb:cc -> that lease is stale.
	got := staleLeaseMACs(leases, "192.168.122.100", "52:54:00:aa:bb:cc")
	if !reflect.DeepEqual(got, []string{"52:54:00:49:14:68"}) {
		t.Fatalf("stale .100 lease not found: %v", got)
	}
	// If the lease holder IS the new VM, it is not stale (no release).
	if got := staleLeaseMACs(leases, "192.168.122.100", "52:54:00:49:14:68"); len(got) != 0 {
		t.Fatalf("own lease must not be flagged stale: %v", got)
	}
	// No lease on a different IP.
	if got := staleLeaseMACs(leases, "192.168.122.200", "52:54:00:aa:bb:cc"); len(got) != 0 {
		t.Fatalf("no lease expected on .200: %v", got)
	}
	// Empty / header-only output -> nothing.
	if got := staleLeaseMACs("", "192.168.122.100", "x"); len(got) != 0 {
		t.Fatalf("empty leases must yield nothing: %v", got)
	}
}
