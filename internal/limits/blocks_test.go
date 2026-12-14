package limits

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

// TestBlockOf is the address block a client is in (R70, amended
// 2026-12-14): an IPv4 /24, an IPv6 /48.
func TestBlockOf(t *testing.T) {
	for c, want := range map[Client]Block{
		"192.0.2.7":            "192.0.2.0/24",
		"192.0.2.250":          "192.0.2.0/24",
		"2001:db8:1:2::/64":    "2001:db8:1::/48",
		"2001:db8:1:ff00::/64": "2001:db8:1::/48",
		"2001:db8:2:2::/64":    "2001:db8:2::/48",
		unknownClient:          "unknown",
	} {
		if got := blockOf(c); got != want {
			t.Errorf("blockOf(%q) = %q, want %q", c, got, want)
		}
	}
	// The clients ClientOf makes.
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "[2001:db8:5:6:7::9]:443"
	if got := blockOf(ClientOf(r, netip.Addr{})); got != "2001:db8:5::/48" {
		t.Errorf("from a request: %q", got)
	}
}

// TestLiveBlocks is one block's share of the live sockets (R70, R71,
// amended 2026-12-14): 13 /64s of one /48 used to fill all 50. Now a block
// may take sockets freely while more than half are free; after that the
// free half is kept for blocks holding under a quarter (13), so one block
// holds at most 25, and the radio still fills from several.
func TestLiveBlocks(t *testing.T) {
	l, err := New(Defaults())
	if err != nil {
		t.Fatal(err)
	}
	open := func(c Client) (func(), Refusal, bool) {
		t.Helper()
		return l.Live(c)
	}
	// One /48's 7 clients take 25, 4 each.
	var first []func()
	for i := range 25 {
		r, f, ok := open(Client(fmt.Sprintf("2001:db8:1:%x::/64", i/4)))
		if !ok {
			t.Fatalf("block 1, socket %d: %+v", i+1, f)
		}
		first = append(first, r)
	}
	// Its 26th, from a fresh client in it, is refused as the radio's cap,
	// and the browser's check says the same.
	f, ok := l.LiveCheck("2001:db8:1:99::/64")
	if _, g, ok2 := open("2001:db8:1:99::/64"); ok || ok2 || f != g || f.Status != 503 || f.Code != "radio_full" || f.Seconds() != 30 {
		t.Fatalf("block 1's 26th: %+v / %+v", f, g)
	}
	// Its own clients' caps still answer first.
	if _, f, _ := open("2001:db8:1:0::/64"); f.Code != "too_many_live" {
		t.Errorf("a full client in a full block: %+v", f)
	}
	// Another block takes its share, 13, and no more.
	for i := range 13 {
		if _, f, ok := open(Client(fmt.Sprintf("2001:db8:2:%x::/64", i/4))); !ok {
			t.Fatalf("block 2, socket %d: %+v", i+1, f)
		}
	}
	if _, f, ok := open("2001:db8:2:99::/64"); ok || f.Code != "radio_full" {
		t.Fatalf("block 2's 14th: %+v", f)
	}
	// IPv4 /24s are blocks too: one takes 12, to 50 in all.
	for i := range 12 {
		if _, f, ok := open(Client(fmt.Sprintf("198.51.100.%d", i/4))); !ok {
			t.Fatalf("an IPv4 /24, socket %d: %+v", i+1, f)
		}
	}
	if n := l.LiveOpen(); n != 50 {
		t.Fatalf("%d open", n)
	}
	if _, f, ok := open("203.0.113.1"); ok || f.Code != "radio_full" {
		t.Fatalf("the 51st: %+v", f)
	}
	// One of the first block's closes: the place is kept for a block under
	// its share, not given back to the block holding 24.
	first[0]()
	if _, f, ok := open("2001:db8:1:99::/64"); ok || f.Code != "radio_full" {
		t.Fatalf("block 1 after one closed: %+v", f)
	}
	if _, f, ok := open("203.0.113.1"); !ok {
		t.Fatalf("a new block after one closed: %+v", f)
	}
	// With 26 open the radio is still busy: a block at its share is still
	// refused, and one back under it gets in.
	for _, r := range first[1:] {
		r()
	}
	if n := l.LiveOpen(); n != 26 {
		t.Fatalf("%d open", n)
	}
	if _, f, ok := open("2001:db8:2:99::/64"); ok {
		t.Fatalf("block 2 holding 13 at 26 open: %+v", f)
	}
	if _, f, ok := open("2001:db8:1:99::/64"); !ok {
		t.Fatalf("block 1, back under its share: %+v", f)
	}
}

// TestLiveBlocksRaised is the share following raised caps, as the test
// stacks raise them: a block always gets at least one client's cap.
func TestLiveBlocksRaised(t *testing.T) {
	cfg := Defaults()
	cfg.LivePerClient, cfg.LiveTotal = 100, 100
	l, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 100 {
		if _, f, ok := l.Live("127.0.0.1"); !ok {
			t.Fatalf("socket %d: %+v", i+1, f)
		}
	}
}

// TestZipBlocks is one block's share of the zips (R70, R72, amended
// 2026-12-14): 3 clients used to fill all 6. Now a block holds at most 3,
// and once 3 are being sent the rest go only to blocks holding under 2.
func TestZipBlocks(t *testing.T) {
	l, err := New(Defaults())
	if err != nil {
		t.Fatal(err)
	}
	zip := func(c Client) (*Download, Refusal, bool) {
		t.Helper()
		return l.Zip(c)
	}
	var first []*Download
	for _, c := range []Client{"2001:db8:1:1::/64", "2001:db8:1:1::/64", "2001:db8:1:2::/64"} {
		d, f, ok := zip(c)
		if !ok {
			t.Fatalf("block 1, %s: %+v", c, f)
		}
		first = append(first, d)
	}
	if _, f, ok := zip("2001:db8:1:2::/64"); ok || f.Status != 503 || f.Code != "downloads_busy" {
		t.Fatalf("block 1's 4th: %+v", f)
	}
	// A client at its own cap still hears its own refusal.
	if _, f, _ := zip("2001:db8:1:1::/64"); f.Code != "too_many_downloads" {
		t.Errorf("a full client in a full block: %+v", f)
	}
	for _, c := range []Client{"192.0.2.1", "192.0.2.2"} {
		if _, f, ok := zip(c); !ok {
			t.Fatalf("an IPv4 /24, %s: %+v", c, f)
		}
	}
	if _, f, ok := zip("192.0.2.3"); ok || f.Code != "downloads_busy" {
		t.Fatalf("the /24's 3rd: %+v", f)
	}
	if _, f, ok := zip("2001:db8:3:1::/64"); !ok {
		t.Fatalf("a third block: %+v", f)
	}
	if n := l.ZipsOpen(); n != 6 {
		t.Fatalf("%d open", n)
	}
	// Done gives the block its place back, once.
	first[0].Done()
	first[0].Done()
	if _, f, ok := zip("2001:db8:1:2::/64"); ok || f.Code != "downloads_busy" {
		t.Fatalf("block 1 holding 2 at 5 open: %+v", f)
	}
	if _, f, ok := zip("2001:db8:4:1::/64"); !ok {
		t.Fatalf("a fourth block: %+v", f)
	}
}

// zipServer serves a counted zip of size bytes, at speed, to whoever
// asks, and says how each one ended on ended. Other paths answer "ok",
// on the same connection.
func zipServer(t *testing.T, l *Limits, size int, ended chan<- error) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/zip" {
			_, _ = io.WriteString(w, "ok")
			return
		}
		d, f, ok := l.Zip("192.0.2.1")
		if !ok {
			f.Write(w)
			return
		}
		defer d.Done()
		pw := d.Writer(r.Context(), w)
		pw.Header().Set("Content-Length", fmt.Sprint(size))
		pw.WriteHeader(200)
		chunk := make([]byte, 64<<10)
		var err error
		for left := size; left > 0 && err == nil; left -= len(chunk) {
			_, err = pw.Write(chunk[:min(left, len(chunk))])
		}
		ended <- err
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestZipStalled is a listener that stops reading (R72, amended
// 2026-12-14): its writes run out of allowance, the handler returns, and
// the place is free.
func TestZipStalled(t *testing.T) {
	cfg := Defaults()
	cfg.ZipSpeed, cfg.ZipSpeedTotal = 1000*MB, 1000*MB
	l, err := New(cfg, WithZipAllowance(64_000, 300*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	srv := zipServer(t, l, 512<<20, ended)
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// Asks, then never reads.
	if _, err := io.WriteString(conn, "GET /zip HTTP/1.1\r\nHost: x\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ended:
		if err == nil {
			t.Fatal("the zip finished without its listener reading")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("a stalled listener kept its zip")
	}
	deadline := time.Now().Add(5 * time.Second)
	for l.ZipsOpen() != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("%d zips still counted", l.ZipsOpen())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestZipPacedNotStalled is a zip the server slows, read at once: waiting
// for the speed limits isn't the listener's, so a minimum far above the
// zip's speed never cuts it off, and the connection's next request isn't
// left a deadline.
func TestZipPacedNotStalled(t *testing.T) {
	cfg := Defaults()
	cfg.ZipSpeed = 200_000 // 1 MB takes 5 s
	l, err := New(cfg, WithZipAllowance(10*MB, 100*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	srv := zipServer(t, l, 1_000_000, ended)
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	br := bufio.NewReader(conn)
	get := func(path string) *http.Response {
		t.Helper()
		if _, err := io.WriteString(conn, "GET "+path+" HTTP/1.1\r\nHost: x\r\n\r\n"); err != nil {
			t.Fatal(err)
		}
		res, err := http.ReadResponse(br, nil)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return res
	}
	res := get("/zip")
	n, err := io.Copy(io.Discard, res.Body)
	if err != nil || n != 1_000_000 {
		t.Fatalf("read %d: %v", n, err)
	}
	if err := <-ended; err != nil {
		t.Fatalf("the zip ended with %v", err)
	}
	// Well past any deadline the zip set, the same connection still works.
	time.Sleep(500 * time.Millisecond)
	res = get("/next")
	if b, err := io.ReadAll(res.Body); err != nil || string(b) != "ok" {
		t.Fatalf("the next request: %q %v", b, err)
	}
}
