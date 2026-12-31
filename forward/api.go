package forward

import (
	"bytes"
	"cmp"
	_ "embed"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"

	"github.com/injoyai/frame/fiber"
)

//go:embed index.html
var index []byte

//go:embed editor.js
var editor []byte

//go:embed style.css
var style []byte

func Run(port int, filename string, use ...fiber.Middle) error {
	if err := initDB(filename); err != nil {
		return err
	}
	s := newServer(use...)
	s.SetPort(port)
	return s.Run()
}

func newServer(use ...fiber.Middle) *fiber.Server {
	s := fiber.Default()
	s.Use(use...)
	s.GET("/", func(c fiber.Ctx) { c.Html200(index) })
	s.GET("/editor.js", func(c fiber.Ctx) {
		c.Custom200(editor, http.Header{"Content-Type": {"text/javascript; charset=utf-8"}})
	})
	s.GET("/style.css", func(c fiber.Ctx) { c.Custom200(style, http.Header{"Content-Type": {"text/css; charset=utf-8"}}) })
	s.Group("/api", func(g fiber.Grouper) {
		g.GET("/forward/canvas", getCanvas)
		g.PUT("/forward/canvas", putCanvas)
		g.GET("/forward/status/all", allStatus)
		g.GET("/forward/all", GetForwardAll)
		g.POST("/forward", PostForward)
		g.PUT("/forward", PutForward)
		g.DELETE("/forward", DelForward)
		g.PUT("/forward/enable", EnableForward)
		g.PUT("/forward/disable", DisableForward)
		g.POST("/forward/test", testFlow)
		g.GET("/forward/status", getStatus)
	})
	return s
}

func getCanvas(c fiber.Ctx) {
	control.Lock()
	defer control.Unlock()
	c.Succ(board.Flow)
}

func checkFlow(c fiber.Ctx, err error) {
	var problem *nodeError
	if errors.As(err, &problem) {
		c.Json200(map[string]any{"code": 400, "msg": problem.err.Error(), "node": problem.id})
		return
	}
	c.CheckErr(err)
}

func putCanvas(c fiber.Ctx) {
	var req struct {
		Flow  Flow   `json:"flow"`
		Start string `json:"start"`
	}
	c.Parse(&req)
	control.Lock()
	defer control.Unlock()
	if err := saveCanvas(req.Flow, req.Start); err != nil {
		checkFlow(c, err)
		return
	}
	c.Succ(board.Flow)
}

func GetForwardAll(c fiber.Ctx) {
	control.Lock()
	defer control.Unlock()
	ls := []Forward{}
	for _, n := range board.Nodes {
		if n.isEntry() {
			ls = append(ls, board.forward(n))
		}
	}
	slices.SortFunc(ls, func(a, b Forward) int { return cmp.Compare(b.ID, a.ID) })
	c.Succ(ls, int64(len(ls)))
}

func PostForward(c fiber.Ctx) {
	var f Forward
	c.Parse(&f)
	control.Lock()
	defer control.Unlock()
	next := board.clone()
	f.ID = next.LastID + 1
	c.CheckErr(next.appendForward(f, true))
	c.CheckErr(network.apply(next, false, ""))
	c.Succ(board.forward(*board.entry(f.ID)))
}

func PutForward(c fiber.Ctx) {
	var f Forward
	c.Parse(&f)
	control.Lock()
	defer control.Unlock()
	c.CheckErr(updateForward(f))
	c.Succ(board.forward(*board.entry(f.ID)))
}

func DelForward(c fiber.Ctx) {
	control.Lock()
	defer control.Unlock()
	if n := board.entry(c.GetInt64("id")); n != nil {
		c.CheckErr(network.apply(board.without(n.ID), false, ""))
	}
	c.Succ(nil)
}

func EnableForward(c fiber.Ctx)  { toggle(c, true) }
func DisableForward(c fiber.Ctx) { toggle(c, false) }
func toggle(c fiber.Ctx, enable bool) {
	control.Lock()
	defer control.Unlock()
	if err := network.toggle(c.GetInt64("id"), enable); err != nil {
		checkFlow(c, err)
		return
	}
	c.Succ(nil)
}

type listenerStatus struct {
	Running bool              `json:"running"`
	Enable  bool              `json:"enable"`
	Error   string            `json:"error"`
	Nodes   map[string]metric `json:"nodes,omitempty"`
	Edges   map[string]int64  `json:"edges,omitempty"`
}

func statuses() map[string]listenerStatus {
	out := map[string]listenerStatus{}
	for _, n := range board.Nodes {
		if n.isEntry() {
			out[n.ID] = listenerStatus{Enable: n.Enable, Error: network.failures[n.ID]}
		}
	}
	for _, p := range *network.active.Load() {
		m := p.stats
		s := out[p.entry.ID]
		s.Running = s.Error == ""
		m.mu.Lock()
		s.Nodes, s.Edges = maps.Clone(m.nodes), maps.Clone(m.edges)
		m.mu.Unlock()
		out[p.entry.ID] = s
	}
	return out
}

func allStatus(c fiber.Ctx) {
	control.Lock()
	defer control.Unlock()
	c.Succ(statuses())
}

func getStatus(c fiber.Ctx) {
	id, err := strconv.ParseInt(c.Query("id"), 10, 64)
	c.CheckErr(err)
	control.Lock()
	defer control.Unlock()
	n := board.entry(id)
	if n == nil {
		c.Fail("找不到该转发流程")
		return
	}
	c.Succ(statuses()[n.ID])
}

func testFlow(c fiber.Ctx) {
	var r struct {
		Entry  string `json:"entry"`
		Flow   Flow   `json:"flow"`
		Port   int    `json:"port"`
		Source string `json:"source"`
		Target string `json:"target"`
		Data   string `json:"data"`
		Hex    bool   `json:"hex"`
	}
	c.Parse(&r)
	var p *plan
	var err error
	if r.Entry == "" {
		p, err = compile(&r.Flow)
	} else {
		p, err = r.Flow.compileEntry(r.Entry)
		if p != nil {
			r.Port = p.entry.Port
		}
	}
	if err != nil {
		checkFlow(c, err)
		return
	}
	in := &input{source: r.Source, port: r.Port}
	if _, err = netip.ParseAddr(in.source); err != nil {
		c.Fail("请填写来源 IP")
	}
	if p.entry.Kind == "tcp" {
		data := []byte(r.Data)
		if r.Hex {
			data, err = decodeHex(r.Data)
			c.CheckErr(err)
		}
		in.reader = bytes.NewReader(data)
	} else {
		in.target = r.Target
		in.host, _, err = net.SplitHostPort(r.Target)
		c.CheckErr(err)
	}
	var t trace
	_, err = p.decide(in, nil, &t)
	if err != nil {
		t.Error = err.Error()
	}
	c.Succ(t)
}
