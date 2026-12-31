package forward

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// 一个版本覆盖所有监听。每次 Accept 后只取一次快照，已接入的连接一直持有原计划。
type routeTable map[net.Listener]*plan

type router struct {
	active   atomic.Pointer[routeTable]
	failures map[string]string
}

func (r *router) serve(l net.Listener) {
	for {
		conn, err := l.Accept()
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				control.Lock()
				if p := (*r.active.Load())[l]; p != nil {
					r.failures[p.entry.ID] = err.Error()
					l.Close()
				}
				control.Unlock()
			}
			return
		}
		p := (*r.active.Load())[l]
		if p == nil {
			conn.Close()
			return
		}
		go p.handle(conn, p.entry.Port)
	}
}

func (n Node) endpoint() string { return net.JoinHostPort(n.Address, strconv.Itoa(n.Port)) }

// 只占用新增端口，提交成功前不接入新连接。按绑定地址复用可同时交换两个监听的端口。
func (r *router) apply(next canvas, startup bool, toggleID string) error {
	plans, err := compileCanvas(&next.Flow)
	if err != nil {
		return err
	}
	old := *r.active.Load()
	available := map[string]net.Listener{}
	for l, p := range old {
		if r.failures[p.entry.ID] == "" {
			available[p.entry.endpoint()] = l
		}
	}
	table := routeTable{}
	failures := map[string]string{}
	// 先复用已有监听，最后绑定本次开启的入口。端口冲突时应标记新入口。
	order := make([]*plan, 0, len(plans))
	for _, n := range next.Nodes {
		if plans[n.ID] == nil || n.ID == toggleID {
			continue
		}
		// 单独启停不重试其他入口先前失败的绑定。
		if toggleID != "" && r.failures[n.ID] != "" {
			failures[n.ID] = r.failures[n.ID]
			continue
		}
		order = append(order, plans[n.ID])
	}
	if p := plans[toggleID]; p != nil {
		order = append(order, p)
	}
	for _, p := range order {
		n := p.entry
		addr := n.endpoint()
		l := available[addr]
		if l != nil {
			delete(available, addr)
			if prior := old[l]; prior.entry.ListenerID == n.ListenerID {
				p.stats = prior.stats
			}
		} else {
			l, err = net.Listen("tcp", addr)
			if err != nil {
				if startup {
					failures[n.ID] = err.Error()
					continue
				}
				table.closeExcept(old)
				return &nodeError{n.ID, err}
			}
		}
		table[l] = p
	}
	return r.publish(next, table, failures, startup)
}

// 从已保存的画布启停。新开启的路径与已有路径一起编译，保证下游节点共享。
func (r *router) toggle(id int64, enable bool) error {
	next := board.clone()
	n := next.entry(id)
	if n == nil {
		return errors.New("找不到该转发流程")
	}
	if n.Enable == enable && r.failures[n.ID] == "" {
		return nil
	}
	n.Enable = enable
	return r.apply(next, false, n.ID)
}

func (t routeTable) closeExcept(keep routeTable) {
	for l := range t {
		if keep[l] == nil {
			l.Close()
		}
	}
}

func (r *router) publish(next canvas, table routeTable, failures map[string]string, startup bool) error {
	old := *r.active.Load()
	if !startup {
		if err := next.persist(); err != nil {
			table.closeExcept(old)
			return err
		}
	}
	board = next
	r.failures = failures
	r.active.Store(&table)
	old.closeExcept(table)
	for l := range table {
		if old[l] == nil {
			go r.serve(l)
		}
	}
	return nil
}

type metric struct {
	Hits   int64  `json:"hits"`
	Active int64  `json:"active"`
	Error  string `json:"error,omitempty"`
}
type counters struct {
	mu    sync.Mutex
	nodes map[string]metric
	edges map[string]int64
}

func (m *counters) record(t *trace, delta int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.nodes == nil {
		m.nodes = make(map[string]metric)
		m.edges = make(map[string]int64)
	}
	for _, id := range t.Nodes {
		v := m.nodes[id]
		v.Active += delta
		if delta > 0 {
			v.Hits++
			v.Error = ""
		}
		m.nodes[id] = v
	}
	if delta > 0 {
		for _, id := range t.Edges {
			m.edges[id]++
		}
	}
	if t.Error != "" {
		id := t.Nodes[len(t.Nodes)-1]
		v := m.nodes[id]
		v.Error = t.Error
		m.nodes[id] = v
	}
}

func (p *plan) decide(c *input, session *session, t *trace) (*step, error) {
	t.Nodes = []string{p.entry.ID}
	ctx := context.Background()
	if p.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, p.timeout)
		defer cancel()
		if session != nil {
			deadline, _ := ctx.Deadline()
			session.conn.SetDeadline(deadline)
			defer session.conn.SetDeadline(time.Time{})
		}
	}
	var err error
	if session != nil {
		err = session.handshake(c)
	}
	var end *step
	if err == nil {
		end, err = p.route(ctx, c, t)
	}
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		return nil, fmt.Errorf("判断超时（%s）", p.timeout)
	}
	return end, err
}

func (p *plan) handle(conn net.Conn, port int) {
	defer conn.Close()
	host, _, _ := net.SplitHostPort(conn.RemoteAddr().String())
	c := &input{source: host, port: port}
	s := &session{conn: conn, kind: p.entry.Kind}
	var t trace
	end, err := p.decide(c, s, &t)
	p.stats.record(&t, 1)
	defer p.stats.record(&t, -1)
	if err != nil {
		t.Error = err.Error()
		s.reply(false)
		return
	}
	if end.Kind == "reject" {
		if end.Delay > 0 {
			// 只限制读取，保留代理的拒绝响应。客户端提前关闭写端时立即结束等待。
			if err := conn.SetReadDeadline(time.Now().Add(time.Duration(end.Delay) * time.Second)); err != nil {
				t.Error = err.Error()
			} else {
				io.Copy(io.Discard, conn)
			}
		}
		s.reply(false)
		return
	}
	out, err := dialAction(end, c.target)
	if err != nil {
		t.Error = err.Error()
		s.reply(false)
		return
	}
	defer out.Close()
	if err = s.transfer(c, out); err != nil && !errors.Is(err, net.ErrClosed) {
		t.Error = err.Error()
	}
}
