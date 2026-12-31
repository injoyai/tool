package forward

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"

	"golang.org/x/net/proxy"
)

// 在原始 TCP 流中查看 HTTP Host 或 TLS ClientHello。握手只用于读取
// ServerName，绝不向客户端写入 TLS 消息，最终仍由目标服务器握手。
type helloReader struct {
	net.Conn
	r io.Reader
}

func (h helloReader) Read(b []byte) (int, error)  { return h.r.Read(b) }
func (h helloReader) Write(b []byte) (int, error) { return len(b), nil }

func (c *input) sniffHost() (string, error) {
	start, err := c.peek(1)
	if err != nil {
		return "", err
	}
	r := io.MultiReader(bytes.NewReader(c.buf.Bytes()), io.TeeReader(c.reader, &c.buf))
	if start[0] == 22 {
		var name string
		done := errors.New("已读取 ClientHello")
		server := tls.Server(helloReader{r: r}, &tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
			name = h.ServerName
			return nil, done
		}})
		if err := server.Handshake(); !errors.Is(err, done) {
			return "", err
		}
		return name, nil
	}
	if start[0] < 'A' || start[0] > 'Z' {
		return "", nil
	}
	req, err := http.ReadRequest(bufio.NewReader(r))
	if err != nil {
		return "", err
	}
	if host, _, err := net.SplitHostPort(req.Host); err == nil {
		return host, nil
	}
	return req.Host, nil
}

type session struct {
	conn    net.Conn
	reader  *bufio.Reader
	kind    string
	request *http.Request
	ready   bool
}

func (s *session) handshake(c *input) error {
	if s.kind == "tcp" {
		c.reader = s.conn
		return nil
	}
	s.reader = bufio.NewReader(s.conn)
	if s.kind == "mixed" {
		first, err := s.reader.Peek(1)
		if err != nil {
			return err
		}
		s.kind = "http"
		if first[0] == 5 {
			s.kind = "socks5"
		}
	}
	if s.kind == "socks5" {
		target, err := s.socksConnect()
		if err != nil {
			return err
		}
		c.target = target
	} else {
		req, err := http.ReadRequest(s.reader)
		if err != nil {
			return err
		}
		s.request = req
		c.target = req.URL.Host
		if req.Method != http.MethodConnect {
			if req.URL.Scheme != "http" || req.URL.Hostname() == "" {
				return errors.New("需要 HTTP 代理请求或 CONNECT")
			}
			if req.URL.Port() == "" {
				c.target = net.JoinHostPort(req.URL.Hostname(), "80")
			}
		}
	}
	host, _, err := net.SplitHostPort(c.target)
	c.host = host
	return err
}

// SOCKS5 入站只处理无需认证的 TCP CONNECT。
func (s *session) socksConnect() (string, error) {
	var buf [4]byte
	r := s.reader
	if _, err := io.ReadFull(r, buf[:2]); err != nil {
		return "", err
	}
	methods := make([]byte, int(buf[1]))
	if _, err := io.ReadFull(r, methods); err != nil {
		return "", err
	}
	if buf[0] != 5 || bytes.IndexByte(methods, 0) < 0 {
		s.conn.Write([]byte{5, 255})
		return "", errors.New("需要 SOCKS5 无认证模式")
	}
	if _, err := s.conn.Write([]byte{5, 0}); err != nil {
		return "", err
	}
	s.ready = true
	if _, err := io.ReadFull(r, buf[:]); err != nil {
		return "", err
	}
	if buf[0] != 5 || buf[1] != 1 {
		return "", errors.New("仅支持 SOCKS5 CONNECT")
	}
	var host string
	switch buf[3] {
	case 1, 4:
		size := 4
		if buf[3] == 4 {
			size = 16
		}
		ip := make(net.IP, size)
		if _, err := io.ReadFull(r, ip); err != nil {
			return "", err
		}
		host = ip.String()
	case 3:
		n, err := r.ReadByte()
		if err != nil {
			return "", err
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return "", err
		}
		host = string(b)
	default:
		return "", errors.New("无效的 SOCKS5 地址类型")
	}
	if _, err := io.ReadFull(r, buf[:2]); err != nil {
		return "", err
	}
	return net.JoinHostPort(host, strconv.Itoa(int(buf[0])*256+int(buf[1]))), nil
}

func (s *session) reply(ok bool) error {
	switch s.kind {
	case "socks5":
		if !s.ready {
			return nil
		}
		code := byte(1)
		if ok {
			code = 0
		}
		_, err := s.conn.Write([]byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0})
		return err
	case "http":
		if !ok {
			_, err := io.WriteString(s.conn, "HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\nContent-Length: 0\r\n\r\n")
			return err
		}
		if s.request.Method == http.MethodConnect {
			_, err := io.WriteString(s.conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
			return err
		}
	}
	return nil
}

type readConn struct {
	net.Conn
	reader io.Reader
}

func (c readConn) Read(b []byte) (int, error) { return c.reader.Read(b) }

func dialAction(s *step, target string) (net.Conn, error) {
	switch s.Kind {
	case "forward", "dynamic":
		target = s.Address
	case "proxy":
		u, err := url.Parse(s.Address)
		if err != nil {
			return nil, err
		}
		if u.Scheme == "socks5" {
			d, err := proxy.SOCKS5("tcp", u.Host, nil, proxy.Direct)
			if err != nil {
				return nil, err
			}
			return d.Dial("tcp", target)
		}
		conn, err := net.Dial("tcp", u.Host)
		if err != nil {
			return nil, err
		}
		req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Host: target}, Host: target}
		if err = req.Write(conn); err != nil {
			conn.Close()
			return nil, err
		}
		r := bufio.NewReader(conn)
		resp, err := http.ReadResponse(r, req)
		if err != nil {
			conn.Close()
			return nil, err
		}
		if resp.StatusCode/100 != 2 {
			conn.Close()
			return nil, fmt.Errorf("上游代理返回 %s", resp.Status)
		}
		return readConn{conn, r}, nil
	}
	return net.Dial("tcp", target)
}

func (s *session) transfer(c *input, out net.Conn) error {
	if err := s.reply(true); err != nil {
		return err
	}
	if s.request != nil && s.request.Method != http.MethodConnect {
		// 一次连接只选一次目标。普通 HTTP 请求结束时关闭，避免复用到另一站点。
		req := s.request
		req.Close = true
		req.Host = req.URL.Host
		req.Header.Del("Proxy-Authorization")
		req.Header.Del("Proxy-Connection")
		if err := req.Write(out); err != nil {
			return err
		}
		_, err := io.Copy(s.conn, out)
		return err
	}
	var r io.Reader = s.reader
	if s.kind == "tcp" {
		r = io.MultiReader(&c.buf, s.conn)
	}
	// 目标先关闭时通知客户端结束；客户端只关闭写端时，仍需收完目标的响应。
	sent := make(chan error, 1)
	go func() {
		_, err := io.Copy(out, r)
		if tcp, ok := out.(interface{ CloseWrite() error }); ok && err == nil {
			tcp.CloseWrite()
		} else {
			out.Close()
		}
		sent <- err
	}()
	_, err := io.Copy(s.conn, out)
	s.conn.Close()
	out.Close()
	sendErr := <-sent
	if err != nil && !errors.Is(err, net.ErrClosed) {
		return err
	}
	return sendErr
}
