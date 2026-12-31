package forward

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"

	"github.com/injoyai/goutil/database/sqlite"
	"github.com/injoyai/goutil/database/xorms"
)

var (
	DB      *xorms.Engine
	control sync.Mutex
	board   canvas
	network router
)

type canvas struct {
	Flow
	LastID int64 `json:"lastId"`
}

func initDB(filename string) error {
	var err error
	DB, err = sqlite.NewXorm(filename)
	if err != nil {
		return err
	}
	if _, err = DB.Exec("CREATE TABLE IF NOT EXISTS canvas (id INTEGER PRIMARY KEY, graph TEXT NOT NULL)"); err != nil {
		return err
	}
	var raw string
	found, err := DB.SQL("SELECT graph FROM canvas WHERE id=1").Get(&raw)
	if err != nil {
		return err
	}
	var next canvas
	if found {
		if err = json.Unmarshal([]byte(raw), &next); err != nil {
			return err
		}
	} else {
		// 只读旧表。已有画布即使删空，也不再导入旧记录。
		// 旧版 ORM 创建 Forward，部分旧库使用小写表名。
		var table string
		exists, err := DB.SQL("SELECT name FROM sqlite_master WHERE type='table' AND name='forward' COLLATE NOCASE").Get(&table)
		if err != nil {
			return err
		}
		if exists {
			var rows []Forward
			if err = DB.SQL("SELECT * FROM forward ORDER BY id").Find(&rows); err != nil {
				return err
			}
			for _, f := range rows {
				if f.Graph != "" {
					if err = json.Unmarshal([]byte(f.Graph), &f.Flow); err != nil {
						return fmt.Errorf("读取监听 %d：%w", f.ID, err)
					}
				}
				if err = next.appendForward(f, true); err != nil {
					return fmt.Errorf("迁移监听 %d：%w", f.ID, err)
				}
			}
			if len(rows) > 0 {
				if _, err = compileCanvas(&next.Flow); err != nil {
					return err
				}
				if err = next.persist(); err != nil {
					return err
				}
			}
		}
	}
	network.active.Store(&routeTable{})
	return network.apply(next, true, "")
}

func (c *canvas) persist() error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	// 全部节点、连线和启动状态在同一次 SQLite 写事务中替换。
	_, err = DB.Exec("INSERT OR REPLACE INTO canvas(id,graph) VALUES(1,?)", string(raw))
	return err
}

func (c *canvas) entry(id int64) *Node {
	for i, n := range c.Nodes {
		if n.isEntry() && n.ListenerID == id {
			return &c.Nodes[i]
		}
	}
	return nil
}

// 启停独立于编辑草稿。保存时按稳定节点 ID 保留最新状态，新增入口默认停止。
func saveCanvas(f Flow, start string) error {
	if f.Nodes == nil {
		return errors.New("缺少画布节点")
	}
	previous := map[string]Node{}
	for _, n := range board.Nodes {
		if n.isEntry() {
			previous[n.ID] = n
		}
	}
	next := canvas{Flow: f, LastID: board.LastID}
	next.Timeout = 0
	for i := range next.Nodes {
		n := &next.Nodes[i]
		if !n.isEntry() {
			continue
		}
		old := previous[n.ID]
		n.ListenerID, n.Enable = old.ListenerID, old.Enable
		if n.ListenerID == 0 {
			next.LastID++
			n.ListenerID = next.LastID
		}
		if n.ID == start {
			n.Enable = true
		}
	}
	return network.apply(next, false, start)
}

// Forward 是旧库及单监听接口的读写格式。画布中每个节点只存一份。
type Forward struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Port    int    `json:"port"`
	Address string `json:"address"`
	Enable  bool   `json:"enable"`
	Graph   string `json:"-" xorm:"TEXT"`
	Flow    *Flow  `json:"flow" xorm:"-"`
	Running bool   `json:"running" xorm:"-"`
	Error   string `json:"error" xorm:"-"`
}

func (c *canvas) appendForward(f Forward, offset bool) error {
	if f.Flow == nil {
		f.Flow = fixedFlow(f.Address)
	}
	if _, err := compile(f.Flow); err != nil {
		return err
	}
	used := map[string]bool{}
	var bottom float64
	for i, n := range c.Nodes {
		used[n.ID] = true
		if i == 0 || n.Y > bottom {
			bottom = n.Y
		}
	}
	for _, e := range c.Edges {
		used[e.ID] = true
	}
	unique := func(id string) string {
		for used[id] {
			id = strconv.FormatInt(f.ID, 10) + "_" + id
		}
		used[id] = true
		return id
	}
	var shift float64
	if offset && len(c.Nodes) > 0 {
		top := f.Flow.Nodes[0].Y
		for _, n := range f.Flow.Nodes {
			top = min(top, n.Y)
		}
		shift = bottom + 190 - top
	}
	ids := map[string]string{}
	for _, n := range f.Flow.Nodes {
		ids[n.ID] = unique(n.ID)
		n.ID = ids[n.ID]
		n.Y += shift
		if n.isEntry() {
			n.ListenerID, n.Name, n.Port, n.Enable, n.Timeout = f.ID, f.Name, f.Port, f.Enable, f.Flow.Timeout
		}
		c.Nodes = append(c.Nodes, n)
	}
	for _, e := range f.Flow.Edges {
		e.ID, e.From, e.To = unique(e.ID), ids[e.From], ids[e.To]
		c.Edges = append(c.Edges, e)
	}
	c.LastID = max(c.LastID, f.ID)
	return nil
}

func (f *Flow) reachable(roots ...string) map[string]bool {
	out := map[string][]string{}
	for _, e := range f.Edges {
		if e.To != "" {
			out[e.From] = append(out[e.From], e.To)
		}
	}
	seen := map[string]bool{}
	for len(roots) > 0 {
		id := roots[0]
		roots = roots[1:]
		if !seen[id] {
			seen[id] = true
			roots = append(roots, out[id]...)
		}
	}
	return seen
}

func (f *Flow) subset(keep map[string]bool) Flow {
	part := Flow{Nodes: []Node{}, Edges: []Edge{}}
	for _, n := range f.Nodes {
		if keep[n.ID] {
			part.Nodes = append(part.Nodes, n)
		}
	}
	for _, e := range f.Edges {
		if keep[e.From] && (e.To == "" || keep[e.To]) {
			part.Edges = append(part.Edges, e)
		}
	}
	return part
}

func (c *canvas) forward(n Node) Forward {
	part := c.subset(c.reachable(n.ID))
	part.Timeout = n.Timeout
	f := Forward{ID: n.ListenerID, Name: n.Name, Port: n.Port, Enable: n.Enable, Flow: &part, Error: network.failures[n.ID]}
	f.Running = n.Enable && f.Error == ""
	if len(part.Nodes) == 2 {
		for _, v := range part.Nodes {
			if v.Kind == "forward" {
				f.Address = v.Address
			}
		}
	}
	return f
}

func (c *canvas) without(id string) canvas {
	// 独立草稿也可能引用同一个下游。只移除该监听独占的部分。
	related := c.reachable(id)
	var roots []string
	for _, n := range c.Nodes {
		if !related[n.ID] {
			roots = append(roots, n.ID)
		}
	}
	return canvas{Flow: c.subset(c.reachable(roots...)), LastID: c.LastID}
}

func updateForward(f Forward) error {
	n := board.entry(f.ID)
	if n == nil {
		return errors.New("找不到该转发流程")
	}
	old := board.forward(*n)
	next := board.without(n.ID)
	if len(next.Nodes)+len(old.Flow.Nodes) > len(board.Nodes) {
		return errors.New("此监听包含共享节点，请在全局画布中编辑")
	}
	if f.Flow == nil {
		if old.Address == "" {
			return errors.New("请携带完整流程，避免覆盖已有分支")
		}
		f.Flow = old.Flow
		for i, n := range f.Flow.Nodes {
			if n.Kind == "forward" {
				f.Flow.Nodes[i].Address = f.Address
			}
		}
	}
	f.Enable = n.Enable
	if err := next.appendForward(f, false); err != nil {
		return err
	}
	return network.apply(next, false, "")
}

func (c canvas) clone() canvas {
	c.Nodes = slices.Clone(c.Nodes)
	c.Edges = slices.Clone(c.Edges)
	return c
}
