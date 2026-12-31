package forward

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/proxy"
)

func splitFlow(n Node, match string) *Flow {
	n.ID = "rule"
	return &Flow{Timeout: 1, Nodes: []Node{
		{ID: "in", Kind: "tcp", Address: "127.0.0.1"}, n,
		{ID: "a", Kind: "forward", Address: "127.0.0.1:9101"},
		{ID: "b", Kind: "reject"},
	}, Edges: []Edge{{ID: "start", From: "in", To: "rule"}, {ID: "default", From: "rule", To: "b"}, {ID: "yes", From: "rule", To: "a", Match: match}}}
}

func TestDisabledBranchDoesNotRead(t *testing.T) {
	f := splitFlow(Node{Kind: "data"}, "abc")
	f.Edges[2].Disabled = true
	p := mustCompile(t, f)
	var tr trace
	end, err := p.decide(&input{}, nil, &tr)
	if err != nil || end.ID != "b" {
		t.Fatalf("disabled branch blocked the default: %+v %v", tr, err)
	}
}

func TestSharedProtocolAndTimeout(t *testing.T) {
	g := splitFlow(Node{Kind: "data"}, "abc")
	g.Nodes[0].Timeout = 2
	g.Nodes[0].Enable = true
	g.Nodes = append(g.Nodes, Node{ID: "extra", Kind: "tcp", Timeout: 8, Enable: true})
	g.Edges = append(g.Edges, Edge{ID: "join", From: "extra", To: "rule"})
	plans, err := compileCanvas(g)
	if err != nil {
		t.Fatal(err)
	}
	a, b := plans["in"], plans["extra"]
	if a.entry.fallback.to != b.entry.fallback.to || a.stats == b.stats || a.timeout != 2*time.Second || b.timeout != 8*time.Second {
		t.Fatal("shared rule or independent state lost")
	}
	g.Nodes[4].Kind = "mixed"
	g.Nodes[4].Enable = false
	if plans, err := compileCanvas(g); err != nil || plans["extra"] != nil {
		t.Fatalf("stopped proxy interfered with the TCP route: %v", err)
	}
	g.Nodes[4].Enable = true
	if _, err := compileCanvas(g); err == nil {
		t.Fatal("proxy reached TCP data node")
	}
	g.Nodes[1].Kind = "source"
	g.Edges[2].Match = "127.0.0.1"
	g.Edges[2].Disabled = true
	g.Nodes[0].Kind, g.Nodes[4].Kind = "http", "tcp"
	g.Nodes[2].Kind = "direct"
	if _, err := compileCanvas(g); err == nil {
		t.Fatal("disabled shared proxy-only branch skipped for TCP")
	}
}
func mustCompile(t *testing.T, f *Flow) *plan {
	t.Helper()
	p, err := compile(f)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func TestRoutes(t *testing.T) {
	for _, tc := range []struct {
		kind, match, data string
		hit               bool
	}{
		{"source", "192.168.1.0/24", "", true},
		{"source", "192.168.1.10", "", false},
		{"script", "sensor", "AABB", true},
		{"script", "sensor", "ABBA", false},
		{"data", "hex:4141", "AABB", true},
		{"data", "text", "text-message", true},
		{"domain", "example.org", "GET / HTTP/1.1\r\nHost: sub.Example.org:80\r\n\r\n", true},
		{"domain", "example.org", "GET / HTTP/1.1\r\nHost: notexample.org\r\n\r\n", false},
		{"region", "CN", "GET / HTTP/1.1\r\nHost: example.org\r\n\r\n", true},
		{"dest", "::1/128", "", true},
	} {
		t.Run(tc.kind+tc.match, func(t *testing.T) {
			f := splitFlow(Node{Kind: tc.kind, Regions: "example.org\n10.0.0.0/8", Code: "if (sourceIP === '192.168.1.5' && peek(2)==='AA' && hex(4)==='41414242') return 'sensor'"}, tc.match)
			in := &input{source: "192.168.1.5", reader: strings.NewReader(tc.data)}
			if tc.kind == "dest" {
				f.Nodes[0].Kind = "mixed"
				in.target = "[::1]:8080"
				in.host = "::1"
			}
			p := mustCompile(t, f)
			var tr trace
			end, err := p.decide(in, nil, &tr)
			if err != nil || (end.ID == "a") != tc.hit || len(tr.Edges) != 2 {
				t.Fatalf("%+v %v", tr, err)
			}
			replay, err := io.ReadAll(io.MultiReader(&in.buf, in.reader))
			if err != nil || string(replay) != tc.data {
				t.Fatalf("replay %q %v", replay, err)
			}
		})
	}
}
func TestCompileAndTimeout(t *testing.T) {
	f := splitFlow(Node{Kind: "script", Code: "if ("}, "yes")
	if _, err := compile(f); err == nil {
		t.Fatal("accepted malformed script")
	}
	f.Nodes[1].Code = "while (true) {}"
	p := mustCompile(t, f)
	p.timeout = 30 * time.Millisecond
	var tr trace
	if _, err := p.decide(&input{}, nil, &tr); err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatal(err)
	}
	f.Edges[2].To = "rule"
	if _, err := compile(f); err == nil {
		t.Fatal("accepted cycle")
	}
	f.Edges[2].To = "a"
	f.Edges[1].Match = "other"
	if _, err := compile(f); err == nil {
		t.Fatal("accepted missing fallback")
	}
	if mustCompile(t, fixedFlow("127.0.0.1:80")).timeout != 0 {
		t.Fatal("fixed forward has a deadline")
	}
}

func listen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln
}
func startPlan(t *testing.T, p *plan) string {
	t.Helper()
	l := listen(t)
	p.entry.Port = l.Addr().(*net.TCPAddr).Port
	r := &router{failures: map[string]string{}}
	r.active.Store(&routeTable{l: p})
	go r.serve(l)
	return l.Addr().String()
}
func echo(t *testing.T, label string) string {
	l := listen(t)
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				io.WriteString(conn, label)
				io.Copy(conn, conn)
			}()
		}
	}()
	return l.Addr().String()
}
func connect(t *testing.T, addr string) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	return conn
}
func expectBytes(t *testing.T, c io.Reader, want string) {
	t.Helper()
	got := make([]byte, len(want))
	if _, err := io.ReadFull(c, got); err != nil || string(got) != want {
		t.Fatalf("got %q want %q err=%v", got, want, err)
	}
}

func TestNetworkBranches(t *testing.T) {
	f := splitFlow(Node{Kind: "script", Code: "return hex(2)"}, "AA55")
	f.Nodes[2].Address = echo(t, "A")
	f.Nodes[3] = Node{ID: "b", Kind: "forward", Address: echo(t, "B")}
	addr := startPlan(t, mustCompile(t, f))
	for _, s := range []string{"A\xaa\x55hello", "B\xbb\x02world"} {
		c := connect(t, addr)
		io.WriteString(c, s[1:2])
		io.WriteString(c, s[2:])
		expectBytes(t, c, s)
		c.Close()
	}
	fixed := startPlan(t, mustCompile(t, fixedFlow(f.Nodes[2].Address)))
	expectBytes(t, connect(t, fixed), "A")
}

func TestDynamicForward(t *testing.T) {
	a, b := echo(t, "A"), echo(t, "B")
	g := fixedFlow("")
	g.Nodes[1] = Node{ID: "out", Kind: "dynamic", Code: fmt.Sprintf(`
		if (target) {
			if (host === "device.test" && target === "device.test:443") return %q;
			throw new Error("unexpected target");
		}
		return hex(2) === "AA55" ? %q : %q;
	`, b, a, b)}
	g.Nodes[0].Enable = true
	g.Nodes = append(g.Nodes, Node{ID: "proxy", Kind: "mixed", Enable: true})
	g.Edges = append(g.Edges, Edge{ID: "shared", From: "proxy", To: "out"})
	plans, err := compileCanvas(g)
	if err != nil {
		t.Fatal(err)
	}
	if plans["in"].timeout != 5*time.Second {
		t.Fatal("a direct TCP-to-script connection needs the default decision timeout")
	}
	tcp, mixed := startPlan(t, plans["in"]), startPlan(t, plans["proxy"])
	first, second := connect(t, tcp), connect(t, tcp)
	io.WriteString(first, "\xaa")
	io.WriteString(second, "\xbb\x66two")
	io.WriteString(first, "\x55one")
	expectBytes(t, first, "A\xaa\x55one")
	expectBytes(t, second, "B\xbb\x66two")

	c := connect(t, mixed)
	io.WriteString(c, "CONNECT device.test:443 HTTP/1.1\r\nHost: device.test:443\r\n\r\nhello")
	expectBytes(t, c, "HTTP/1.1 200 Connection Established\r\n\r\nBhello")
	client, err := proxy.SOCKS5("tcp", mixed, nil, &net.Dialer{Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	tunnel, err := client.Dial("tcp", "device.test:443")
	if err != nil {
		t.Fatal(err)
	}
	defer tunnel.Close()
	tunnel.SetDeadline(time.Now().Add(3 * time.Second))
	io.WriteString(tunnel, "world")
	expectBytes(t, tunnel, "Bworld")
	io.WriteString(first, "again")
	expectBytes(t, first, "again")
	if plans["in"].entry.fallback.to.Address != "" {
		t.Fatal("script result leaked into the shared plan")
	}
}

func TestDynamicForwardErrors(t *testing.T) {
	g := fixedFlow("")
	g.Nodes[1] = Node{ID: "out", Kind: "dynamic", Code: "if ("}
	if _, err := compile(g); err == nil {
		t.Fatal("accepted malformed action script")
	}
	for _, code := range []string{"", "return null", "return 42", "return 'missing-port'", "return ':80'", "throw new Error('failed')"} {
		g.Nodes[1].Code = code
		p := mustCompile(t, g)
		var tr trace
		if _, err := p.decide(&input{}, nil, &tr); err == nil || tr.Nodes[len(tr.Nodes)-1] != "out" {
			t.Fatalf("expected action error for %q: %+v %v", code, tr, err)
		}
	}
	g.Nodes[1].Code = "while (true) {}"
	g.Timeout = 2
	p := mustCompile(t, g)
	if p.timeout != 2*time.Second {
		t.Fatal("ignored listener's script timeout")
	}
	p.timeout = 30 * time.Millisecond
	c := connect(t, startPlan(t, p))
	if _, err := c.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("expected timeout close: %v", err)
	}
	p.stats.mu.Lock()
	defer p.stats.mu.Unlock()
	if m := p.stats.nodes["out"]; m.Active != 0 || !strings.Contains(m.Error, "超时") {
		t.Fatalf("metric %+v", m)
	}
}

func TestServerFinishesFirst(t *testing.T) {
	target := listen(t)
	go func() {
		c, err := target.Accept()
		if err == nil {
			io.WriteString(c, "done")
			c.Close()
		}
	}()
	p := mustCompile(t, fixedFlow(target.Addr().String()))
	c := connect(t, startPlan(t, p))
	data, err := io.ReadAll(c)
	if err != nil || string(data) != "done" {
		t.Fatalf("response %q, error %v", data, err)
	}
}

func TestDataTimeout(t *testing.T) {
	p := mustCompile(t, splitFlow(Node{Kind: "data"}, "abc"))
	p.timeout = 50 * time.Millisecond
	c := connect(t, startPlan(t, p))
	c.Write([]byte("a"))
	if _, err := c.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("expected timeout close: %v", err)
	}
	p.stats.mu.Lock()
	defer p.stats.mu.Unlock()
	if m := p.stats.nodes["rule"]; m.Active != 0 || !strings.Contains(m.Error, "超时") {
		t.Fatalf("metric %+v", m)
	}
}

func TestDelayedReject(t *testing.T) {
	for _, tc := range []struct{ kind, request, reply string }{
		{"tcp", "discard this", ""},
		{"http", "CONNECT device.test:443 HTTP/1.1\r\nHost: device.test:443\r\n\r\n", "HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\nContent-Length: 0\r\n\r\n"},
		{"socks5", "\x05\x01\x00\x01\x7f\x00\x00\x01\x01\xbb", "\x05\x01\x00\x01\x00\x00\x00\x00\x00\x00"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			f := splitFlow(Node{Kind: "source"}, "192.0.2.1")
			f.Nodes[0].Kind = tc.kind
			f.Nodes[3].Delay = 1
			p := mustCompile(t, f)
			p.timeout = 300 * time.Millisecond
			addr := startPlan(t, p)
			start := time.Now()
			c := connect(t, addr)
			if tc.kind == "socks5" {
				io.WriteString(c, "\x05\x01\x00")
				expectBytes(t, c, "\x05\x00")
			}
			io.WriteString(c, tc.request)
			if tc.reply != "" {
				expectBytes(t, c, tc.reply)
				if elapsed := time.Since(start); elapsed < time.Second {
					t.Fatalf("proxy sent rejection after only %v", elapsed)
				}
			}
			if _, err := c.Read(make([]byte, 1)); err != io.EOF || time.Since(start) < time.Second {
				t.Fatalf("closed after %v, error %v", time.Since(start), err)
			}
		})
	}
}

func TestRejectClientClose(t *testing.T) {
	f := fixedFlow("")
	f.Nodes[1] = Node{ID: "out", Kind: "reject"}
	c := connect(t, startPlan(t, mustCompile(t, f)))
	if _, err := c.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("default reject did not close: %v", err)
	}
	f.Nodes[1].Delay = 30
	p := mustCompile(t, f)
	client, server := net.Pipe()
	defer client.Close()
	client.SetDeadline(time.Now().Add(time.Second))
	done := make(chan struct{})
	go func() {
		p.handle(server, 9000)
		close(done)
	}()
	// 管道写入完成说明服务端已进入等待，读取数据时不能重置计数。
	if _, err := io.WriteString(client, "ignored"); err != nil {
		t.Fatal(err)
	}
	check := func(active int64) {
		t.Helper()
		p.stats.mu.Lock()
		defer p.stats.mu.Unlock()
		if m := p.stats.nodes["out"]; m.Active != active || m.Hits != 1 || m.Error != "" {
			t.Fatalf("reject metric %+v", m)
		}
	}
	check(1)
	client.Close()
	select {
	case <-done:
		check(0)
	case <-time.After(time.Second):
		t.Fatal("client close did not end the delay")
	}
}

func TestClientHalfClose(t *testing.T) {
	target := listen(t)
	go func() {
		c, err := target.Accept()
		if err == nil {
			defer c.Close()
			data, _ := io.ReadAll(c)
			c.Write(append([]byte("ok:"), data...))
		}
	}()
	f := splitFlow(Node{Kind: "data", Offset: 1}, "A")
	f.Nodes[2].Address = target.Addr().String()
	c := connect(t, startPlan(t, mustCompile(t, f)))
	io.WriteString(c, "cA123")
	c.(*net.TCPConn).CloseWrite()
	expectBytes(t, c, "ok:cA123")
}
func TestProxyChain(t *testing.T) {
	f := fixedFlow("")
	f.Nodes[0].Kind = "mixed"
	f.Nodes[1].Kind = "direct"
	upstream := startPlan(t, mustCompile(t, f))
	dest := echo(t, "hello")
	for _, scheme := range []string{"socks5", "http"} {
		f.Nodes[1].Kind = "proxy"
		f.Nodes[1].Address = scheme + "://" + upstream
		addr := startPlan(t, mustCompile(t, f))
		client, err := proxy.SOCKS5("tcp", addr, nil, &net.Dialer{Timeout: time.Second})
		if err != nil {
			t.Fatal(err)
		}
		c, err := client.Dial("tcp", dest)
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(3 * time.Second))
		io.WriteString(c, "ping")
		expectBytes(t, c, "helloping")
		c.Close()
	}
	c := connect(t, upstream)
	io.WriteString(c, "CONNECT "+dest+" HTTP/1.1\r\nHost: "+dest+"\r\n\r\nping")
	expectBytes(t, c, "HTTP/1.1 200 Connection Established\r\n\r\nhelloping")
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.Copy(w, r.Body) }))
	defer web.Close()
	u, _ := url.Parse("http://" + upstream)
	hc := http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(u)}, Timeout: 3 * time.Second}
	res, err := hc.Post(web.URL+"/hello", "text/plain", strings.NewReader("body"))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	expectBytes(t, res.Body, "body")
}
func TestTLSSNI(t *testing.T) {
	// Capture only a client hello. No certificate or verification override is needed.
	var hello bytes.Buffer
	client, server := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer server.Close()
		r := bufio.NewReader(io.TeeReader(server, &hello))
		b, err := r.Peek(5)
		if err == nil {
			n := int(b[3])*256 + int(b[4])
			io.CopyN(io.Discard, r, int64(5+n))
		}
	}()
	tls.Client(client, &tls.Config{ServerName: "example.com"}).Handshake()
	client.Close()
	<-done
	in := &input{reader: bytes.NewReader(hello.Bytes())}
	host, err := in.sniffHost()
	if err != nil || host != "example.com" || !bytes.Equal(in.buf.Bytes(), hello.Bytes()) {
		t.Fatalf("SNI %q: %v", host, err)
	}
}
