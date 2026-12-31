package forward

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/dop251/goja"
)

type Flow struct {
	Nodes   []Node `json:"nodes"`
	Edges   []Edge `json:"edges"`
	Timeout int    `json:"timeout,omitempty"` // 旧版单入口流程
}

type Node struct {
	ListenerID int64   `json:"listenerId,omitempty"`
	Port       int     `json:"port,omitempty"`
	Timeout    int     `json:"timeout,omitempty"`
	Delay      int     `json:"delay,omitempty"` // 断开连接前等待的秒数
	Enable     bool    `json:"enable,omitempty"`
	ID         string  `json:"id"`
	Kind       string  `json:"kind"`
	Name       string  `json:"name,omitempty"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Address    string  `json:"address,omitempty"`
	Code       string  `json:"code,omitempty"`
	Offset     int     `json:"offset,omitempty"`
	Regions    string  `json:"regions,omitempty"`
}

type Edge struct {
	ID       string `json:"id"`
	From     string `json:"from"`
	To       string `json:"to"`
	Match    string `json:"match"` // 空字符串为默认出口
	Disabled bool   `json:"disabled,omitempty"`
	pending  bool   // 画布上新增但尚未填写的条件，JSON 中为 null
}

// 旧版连线省略 match 时仍是默认出口，只有显式 null 表示条件待填写。
type edgeFields Edge

func (e *Edge) UnmarshalJSON(data []byte) error {
	v := struct {
		*edgeFields
		Match *string `json:"match"`
	}{(*edgeFields)(e), &e.Match}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	e.pending = v.Match == nil
	return nil
}

func (e Edge) MarshalJSON() ([]byte, error) {
	if !e.pending {
		return json.Marshal(edgeFields(e))
	}
	return json.Marshal(struct {
		edgeFields
		Match *string `json:"match"`
	}{edgeFields(e), nil})
}

func fixedFlow(address string) *Flow {
	return &Flow{Timeout: 5, Nodes: []Node{
		{ID: "in", Kind: "tcp", X: 70, Y: 160},
		{ID: "out", Kind: "forward", Address: address, X: 420, Y: 160},
	}, Edges: []Edge{{ID: "link", From: "in", To: "out"}}}
}

// 配置在保存时编译。连接只读自己接入时的版本，节点和连线允许多路汇合。
type plan struct {
	entry   *step
	timeout time.Duration
	stats   *counters
}

type step struct {
	Node
	branches []*branch
	fallback *branch
	program  *goja.Program
	regions  []netip.Prefix
	domains  []string
}

type branch struct {
	Edge
	to     *step
	prefix netip.Prefix
	data   []byte
}

func parsePrefix(s string) (netip.Prefix, error) {
	if ip, err := netip.ParseAddr(s); err == nil {
		return netip.PrefixFrom(ip, ip.BitLen()), nil
	}
	return netip.ParsePrefix(s)
}

func decodeHex(s string) ([]byte, error) {
	return hex.DecodeString(strings.Join(strings.Fields(s), ""))
}

func (f *Flow) compileEntry(id string) (*plan, error) {
	part := f.subset(f.reachable(id))
	plans, err := part.compilePaths(nil)
	if err != nil {
		return nil, err
	}
	if plans[id] == nil {
		return nil, errors.New("请选择监听入口")
	}
	return plans[id], nil
}

// 单入口接口仍使用流程级超时。
func compile(f *Flow) (*plan, error) {
	one := *f
	one.Nodes = slices.Clone(f.Nodes)
	var root string
	for i, n := range one.Nodes {
		if !n.isEntry() {
			continue
		}
		if root != "" {
			return nil, errors.New("单监听接口只能提交一个入口")
		}
		root = n.ID
		one.Nodes[i].Timeout = f.Timeout
	}
	if root == "" {
		return nil, errors.New("缺少监听入口")
	}
	plans, err := one.compilePaths(nil)
	return plans[root], err
}

func (n Node) isEntry() bool {
	switch n.Kind {
	case "tcp", "http", "socks5", "mixed":
		return true
	}
	return false
}

type nodeError struct {
	id  string
	err error
}

func (e *nodeError) Error() string { return fmt.Sprintf("节点 %s：%s", e.id, e.err) }

// 整张画布持久化，只有已开启入口能到达的路径参与运行。
func compileCanvas(f *Flow) (map[string]*plan, error) {
	var roots []string
	for _, n := range f.Nodes {
		if n.isEntry() && n.Enable {
			roots = append(roots, n.ID)
		}
	}
	return f.compilePaths(f.reachable(roots...))
}

// 节点与连线标识在画布内唯一。单入口测试和旧接口传入的完整子图全部校验。
func (f *Flow) compilePaths(keep map[string]bool) (map[string]*plan, error) {
	plans := map[string]*plan{}
	nodes := map[string]*step{}
	for _, n := range f.Nodes {
		if n.ID == "" || nodes[n.ID] != nil {
			return nil, &nodeError{n.ID, errors.New("节点标识为空或重复")}
		}
		s := &step{Node: n}
		nodes[n.ID] = s
		if keep != nil && !keep[n.ID] {
			continue
		}
		if n.isEntry() {
			if n.Timeout < 0 {
				return nil, &nodeError{n.ID, errors.New("判断超时不能为负数")}
			}
			plans[n.ID] = &plan{entry: s, stats: &counters{}}
		} else if err := s.prepare(); err != nil {
			return nil, &nodeError{n.ID, err}
		}
	}
	seen := map[string]bool{}
	for _, e := range f.Edges {
		s, to := nodes[e.From], nodes[e.To]
		if e.ID == "" || seen[e.ID] || s == nil || e.To != "" && (to == nil || to.isEntry()) {
			return nil, &nodeError{e.From, errors.New("连线重复或端点无效")}
		}
		seen[e.ID] = true
		if keep != nil && !keep[e.From] {
			continue
		}
		if e.pending {
			return nil, &nodeError{e.From, errors.New("请填写分支条件")}
		}
		if to == nil {
			return nil, &nodeError{e.From, errors.New("请连接下游节点")}
		}
		if err := s.link(e, to); err != nil {
			return nil, &nodeError{e.From, err}
		}
	}

	// 同一个共享节点可能同时被 TCP 和代理入口使用，两种路径都需要检查。
	type path struct {
		step *step
		tcp  bool
	}
	done := map[path]bool{}
	visiting := map[*step]bool{}
	var visit func(*step, bool) error
	visit = func(s *step, tcp bool) error {
		if visiting[s] {
			return &nodeError{s.ID, errors.New("存在循环连线")}
		}
		key := path{s, tcp}
		if done[key] {
			return nil
		}
		visiting[s] = true
		if tcp && (s.Kind == "direct" || s.Kind == "proxy" || s.Kind == "dest") {
			return &nodeError{s.ID, fmt.Errorf("%s 需要 HTTP 或 SOCKS5 入口提供原始目标", s.Kind)}
		}
		if !tcp && s.Kind == "data" {
			return &nodeError{s.ID, errors.New("数据匹配需要原始 TCP 入口")}
		}
		switch s.Kind {
		case "forward", "dynamic", "proxy", "direct", "reject":
			if s.fallback != nil {
				return &nodeError{s.ID, errors.New("动作节点不能再连接下游")}
			}
		default:
			if s.fallback == nil {
				return &nodeError{s.ID, errors.New("缺少默认连线")}
			}
			if err := visit(s.fallback.to, tcp); err != nil {
				return err
			}
			for _, b := range s.branches {
				if err := visit(b.to, tcp); err != nil {
					return err
				}
			}
		}
		visiting[s] = false
		done[key] = true
		return nil
	}
	for _, n := range f.Nodes {
		if p := plans[n.ID]; p != nil {
			if err := visit(p.entry, n.Kind == "tcp"); err != nil {
				return nil, err
			}
			first := p.entry.fallback.to
			if n.Kind != "tcp" || (first.Kind != "forward" && first.Kind != "reject") {
				p.timeout = time.Duration(n.Timeout) * time.Second
				if p.timeout == 0 {
					p.timeout = 5 * time.Second
				}
			}
		}
	}
	for _, n := range f.Nodes {
		s := nodes[n.ID]
		if keep == nil && !done[path{s, true}] && !done[path{s, false}] {
			return nil, &nodeError{n.ID, errors.New("未接入任何监听")}
		}
		// 所有入口都检查完再移除停用分支，避免漏检共享路径。
		s.branches = slices.DeleteFunc(s.branches, func(b *branch) bool { return b.Disabled })
	}
	return plans, nil
}

func (s *step) prepare() error {
	n := s.Node
	switch n.Kind {
	case "script", "dynamic":
		prog, err := compileScript(n.Code)
		if err != nil {
			return fmt.Errorf("JS：%w", err)
		}
		s.program = prog
	case "data":
		if n.Offset < 0 {
			return errors.New("数据偏移不能为负数")
		}
	case "region":
		for _, v := range strings.Fields(n.Regions) {
			if prefix, err := parsePrefix(v); err == nil {
				s.regions = append(s.regions, prefix)
			} else if strings.ContainsAny(v, "/:") {
				return fmt.Errorf("无效地区网段 %q", v)
			} else {
				s.domains = append(s.domains, v)
			}
		}
		if len(s.regions)+len(s.domains) == 0 {
			return errors.New("请提供地区 IP 网段或域名集")
		}
	case "forward":
		if _, _, err := net.SplitHostPort(n.Address); err != nil {
			return fmt.Errorf("转发地址：%w", err)
		}
	case "proxy":
		u, err := url.Parse(n.Address)
		if err != nil || (u.Scheme != "http" && u.Scheme != "socks5") || u.Hostname() == "" || u.Port() == "" || u.User != nil {
			return errors.New("上游地址应为 http://主机:端口 或 socks5://主机:端口")
		}
	case "reject":
		if n.Delay < 0 {
			return errors.New("断开延迟不能为负数")
		}
	case "source", "domain", "dest", "direct":
	default:
		return fmt.Errorf("未知节点类型 %q", n.Kind)
	}
	return nil
}

func (s *step) link(e Edge, to *step) error {
	b := &branch{Edge: e, to: to}
	if e.Match == "" {
		if e.Disabled {
			return errors.New("默认出口必须启用")
		}
		if s.fallback != nil {
			return errors.New("有多个默认出口")
		}
		s.fallback = b
		return nil
	}
	for _, other := range s.branches {
		if other.Match == e.Match {
			return fmt.Errorf("分支 %q 重复", e.Match)
		}
	}
	switch s.Kind {
	case "source", "dest":
		prefix, err := parsePrefix(e.Match)
		if err != nil {
			return fmt.Errorf("IP 或网段：%w", err)
		}
		b.prefix = prefix
	case "data":
		b.data = []byte(e.Match)
		if v, ok := strings.CutPrefix(e.Match, "hex:"); ok {
			data, err := decodeHex(v)
			if err != nil || len(data) == 0 {
				return fmt.Errorf("十六进制格式错误 %q", v)
			}
			b.data = data
		}
	case "domain", "script":
	case "region":
		if e.Match != "CN" {
			return errors.New("地区命中出口应为 CN")
		}
	default:
		return errors.New("不支持条件出口")
	}
	s.branches = append(s.branches, b)
	return nil
}

// 预读只在命中需要数据的节点时发生，转发时先原样重放已读部分。
type input struct {
	source string
	port   int
	target string
	host   string
	ips    []netip.Addr
	reader io.Reader
	buf    bytes.Buffer
}

func (c *input) peek(n int) ([]byte, error) {
	if c.reader == nil {
		return nil, errors.New("peek 和 hex 仅适用于 TCP 入口")
	}
	if n < 0 {
		return nil, errors.New("读取长度无效")
	}
	if more := n - c.buf.Len(); more > 0 {
		if _, err := io.CopyN(&c.buf, c.reader, int64(more)); err != nil {
			return nil, fmt.Errorf("需要 %d 字节，已收到 %d 字节：%w", n, c.buf.Len(), err)
		}
	}
	return c.buf.Bytes()[:n], nil
}

func domainMatch(host, suffix string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	suffix = strings.TrimSuffix(strings.TrimLeft(strings.ToLower(suffix), "*."), ".")
	return host == suffix || strings.HasSuffix(host, "."+suffix)
}

func (c *input) resolve(ctx context.Context) error {
	if c.ips != nil || c.host == "" {
		return nil
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", c.host)
	if err != nil {
		return err
	}
	c.ips = ips
	return nil
}

func (s *step) choose(ctx context.Context, c *input) (*branch, error) {
	if len(s.branches) == 0 {
		return s.fallback, nil
	}
	var result string
	var ips []netip.Addr
	switch s.Kind {
	case "source":
		ip, err := netip.ParseAddr(c.source)
		if err != nil {
			return nil, err
		}
		ips = []netip.Addr{ip}
	case "dest":
		if err := c.resolve(ctx); err != nil {
			return nil, err
		}
		ips = c.ips
	case "domain", "region":
		if c.host == "" {
			host, err := c.sniffHost()
			if err != nil {
				return nil, err
			}
			c.host = host
		}
		if s.Kind == "region" {
			for _, d := range s.domains {
				if domainMatch(c.host, d) {
					result = "CN"
					break
				}
			}
			if result == "" && len(s.regions) > 0 {
				if err := c.resolve(ctx); err != nil {
					return nil, err
				}
				for _, ip := range c.ips {
					for _, prefix := range s.regions {
						if prefix.Contains(ip.Unmap()) {
							result = "CN"
							break
						}
					}
				}
			}
		}
	case "script":
		label, err := s.runScript(ctx, c)
		if err != nil {
			return nil, err
		}
		result = label
	}
	for _, b := range s.branches {
		switch s.Kind {
		case "source", "dest":
			for _, ip := range ips {
				if b.prefix.Contains(ip.Unmap()) {
					return b, nil
				}
			}
		case "domain":
			if domainMatch(c.host, b.Match) {
				return b, nil
			}
		case "data":
			// 逐字节比较，已经不同的前缀不必等待长规则的其余字节。
			matched := true
			for i, v := range b.data {
				data, err := c.peek(s.Offset + i + 1)
				if err != nil {
					return nil, err
				}
				if data[len(data)-1] != v {
					matched = false
					break
				}
			}
			if matched {
				return b, nil
			}
		default:
			if result == b.Match {
				return b, nil
			}
		}
	}
	return s.fallback, nil
}

type trace struct {
	Nodes   []string `json:"nodes"`
	Edges   []string `json:"edges"`
	Action  string   `json:"action"`
	Address string   `json:"address"`
	Delay   int      `json:"delay,omitempty"`
	Error   string   `json:"error,omitempty"`
}

func (p *plan) route(ctx context.Context, c *input, t *trace) (*step, error) {
	s := p.entry
	for s.fallback != nil {
		b, err := s.choose(ctx, c)
		if err != nil {
			return s, err
		}
		t.Edges = append(t.Edges, b.ID)
		s = b.to
		t.Nodes = append(t.Nodes, s.ID)
	}
	if s.Kind == "dynamic" {
		addr, err := s.runScript(ctx, c)
		if err != nil {
			return s, err
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil || host == "" || port == "" {
			return s, errors.New("JS 动态转发应返回主机和端口，例如 127.0.0.1:8080")
		}
		// 编译后的节点由多个连接共享，返回地址只在当前连接生效。
		resolved := *s
		resolved.Address = addr
		s = &resolved
	}
	t.Action, t.Address = s.Kind, s.Address
	if s.Kind == "direct" {
		t.Address = c.target
	} else if s.Kind == "reject" {
		t.Delay = s.Delay
	}
	return s, nil
}
