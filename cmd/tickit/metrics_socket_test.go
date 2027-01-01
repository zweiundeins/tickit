package main

import (
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// NFR-76: under systemd the metrics listener is the socket that
// tickit-metrics.socket holds and passes as "metrics"; without one it is
// opened on -metrics, and an empty -metrics is none. The test runs itself again
// with the socket as descriptor 3, as systemd passes it.
func TestMetricsListenerInherited(t *testing.T) {
	if want := os.Getenv("TEST_INHERITED_METRICS"); want != "" {
		os.Setenv("LISTEN_PID", strconv.Itoa(os.Getpid())) // systemd sets it to the started process
		ln, err := metricsListener("127.0.0.1:0")
		if err != nil || ln == nil {
			t.Fatalf("metricsListener: %v, %v", ln, err)
		}
		defer ln.Close()
		if got := ln.Addr().String(); got != want {
			t.Fatalf("listens on %s, want the inherited %s", got, want)
		}
		return
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	f, err := ln.(*net.TCPListener).File()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cmd := exec.Command(os.Args[0], "-test.run", "^TestMetricsListenerInherited$", "-test.count", "1")
	cmd.ExtraFiles = []*os.File{f}
	cmd.Env = append(os.Environ(), "TEST_INHERITED_METRICS="+ln.Addr().String(), "LISTEN_FDS=1", "LISTEN_FDNAMES=metrics")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("with the socket passed: %v\n%s", err, out)
	}

	own, err := metricsListener("127.0.0.1:0")
	if err != nil || own == nil {
		t.Fatalf("without a socket: %v, %v", own, err)
	}
	own.Close()
	if none, err := metricsListener(""); none != nil || err != nil {
		t.Errorf("-metrics '' without a socket: %v, %v", none, err)
	}
}

// TestMetricsPort checks that the socket systemd passes and the target the
// host's Prometheus scrapes name one port, that the unit takes the socket,
// and that it serves Caddy on its Unix socket and reaches no address, the
// host's loopback included, also with the replica's drop-in.
func TestMetricsPort(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile("../../deploy/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	unit, socket, target := read("tickit.service"), read("tickit-metrics.socket"), read("observability/tickit.metrics.yml")
	m := regexp.MustCompile(`\nListenStream=(127\.0\.0\.1:\d+)\n`).FindStringSubmatch(socket)
	if m == nil {
		t.Fatal("the socket listens on no 127.0.0.1:<port>")
	}
	if !strings.Contains(target, "- targets: ['"+m[1]+"']") {
		t.Errorf("the metrics are on %s, but Prometheus scrapes:\n%s", m[1], target)
	}
	if !strings.Contains(socket, "\nFileDescriptorName=metrics\n") || !strings.Contains(unit, "\nSockets=tickit-metrics.socket\n") {
		t.Error("the unit does not get the socket as metrics")
	}
	if strings.Contains(unit, "-metrics ") {
		t.Error("the unit passes -metrics, which would open a port of its own")
	}
	m = regexp.MustCompile(`\s-addr unix:(\S+)\s`).FindStringSubmatch(unit)
	if m == nil {
		t.Fatal("the unit serves on no Unix socket")
	}
	if caddy := read("tickit.caddy"); !strings.Contains(caddy, "reverse_proxy unix/"+m[1]+" {") {
		t.Errorf("the unit serves on %s, but Caddy proxies elsewhere", m[1])
	}
	if !strings.Contains(unit, "\nIPAddressDeny=any\n") || strings.Contains(unit, "IPAddressAllow=") || strings.Contains(unit, "SocketBindAllow=") {
		t.Error("the unit may reach or bind addresses")
	}
	for _, l := range strings.Split(read("tickit-replica.conf"), "\n") {
		if strings.HasPrefix(l, "IPAddressAllow=") && (strings.Contains(l, "localhost") || strings.Contains(l, "127.0.0.0/8") || strings.Contains(l, "127.0.0.1")) {
			t.Errorf("the replica's drop-in opens loopback: %s", l)
		}
	}
}
