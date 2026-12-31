package forward

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/injoyai/goutil/database/sqlite"
)

func TestSavedFlow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "forward.db")
	legacy, err := sqlite.NewXorm(path)
	if err != nil {
		t.Fatal(err)
	}
	targetA, targetB := echo(t, "A"), echo(t, "B")
	if _, err = legacy.Exec("CREATE TABLE forward (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT, port INTEGER, address TEXT, enable INTEGER)"); err != nil {
		t.Fatal(err)
	}
	if _, err = legacy.Exec("INSERT INTO forward (name,port,address,enable) VALUES (?,?,?,?)", "旧规则", 9000, targetA, 0); err != nil {
		t.Fatal(err)
	}
	legacy.Close()
	openDB := func() {
		t.Helper()
		if err := initDB(path); err != nil {
			t.Fatal(err)
		}
	}
	openDB()
	defer closeTestDB()
	api := testAPI(t)
	var rows []Forward
	if err = json.Unmarshal(api("GET", "/all", nil, true), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Flow.Nodes[1].Address != targetA {
		t.Fatal("legacy target not restored")
	}
	f := rows[0]
	id := map[string]int64{"id": f.ID}
	reservation := listen(t)
	addr := reservation.Addr().String()
	f.Port = reservation.Addr().(*net.TCPAddr).Port
	f.Flow.Nodes[0].Address = "127.0.0.1"
	api("PUT", "", f, true)
	api("PUT", "", map[string]any{"id": f.ID, "port": f.Port, "name": "旧客户端改名", "address": targetA}, true)
	if board.entry(f.ID).Address != "127.0.0.1" {
		t.Fatal("legacy edit changed the listener address")
	}
	api("PUT", "/enable", id, false)
	reservation.Close()
	api("PUT", "/enable", id, true)
	old := connect(t, addr)
	expectBytes(t, old, "A")
	f.Flow = splitFlow(Node{Kind: "script", Code: "return peek(1)"}, "B")
	f.Flow.Nodes[2].Address = targetB
	// 同端口反复修改时不能关闭旧监听，也不能把已接入的流量迁往新目标。
	for i := 0; i < 30; i++ {
		f.Name = fmt.Sprintf("new-%d", i)
		api("PUT", "", f, true)
		c := connect(t, addr)
		io.WriteString(c, "B!")
		expectBytes(t, c, "BB!")
		c.Close()
	}
	io.WriteString(old, "old")
	expectBytes(t, old, "old")
	old.Close()
	f.Flow.Nodes[1].Code = "if ("
	api("PUT", "", f, false)
	closeTestDB()
	openDB()
	c := connect(t, addr)
	io.WriteString(c, "B!")
	expectBytes(t, c, "BB!")
	var status struct {
		Edges   map[string]int
		Running bool
	}
	if err = json.Unmarshal(api("GET", "/status?id=1", nil, true), &status); err != nil || !status.Running || status.Edges["yes"] != 1 {
		t.Fatalf("status after restart %+v: %v", status, err)
	}
	c.Close()
	api("PUT", "/disable", id, true)
	api("DELETE", "", id, true)
	if string(api("GET", "/all", nil, true)) != "[]" {
		t.Fatal("delete failed")
	}
}

func closeTestDB() {
	for l := range *network.active.Load() {
		l.Close()
	}
	DB.Close()
}

func testAPI(t *testing.T) func(string, string, any, bool) json.RawMessage {
	server := newServer()
	return func(method, endpoint string, body any, success bool) json.RawMessage {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/api/forward"+endpoint, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		res, err := server.App.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var result struct {
			Code int
			Msg  string
			Data json.RawMessage
		}
		if err = json.NewDecoder(res.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		if (result.Code == 200) != success {
			t.Fatalf("unexpected response %d %s", result.Code, result.Msg)
		}
		return result.Data
	}
}

func TestSharedCanvas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "canvas.db")
	if err := initDB(path); err != nil {
		t.Fatal(err)
	}
	defer closeTestDB()
	api := testAPI(t)
	a, b := listen(t), listen(t)
	addrA, addrB := a.Addr().String(), b.Addr().String()
	upA, upB := echo(t, "A"), echo(t, "B")
	g := splitFlow(Node{Kind: "script", Code: "return 'pass'"}, "pass")
	g.Nodes[0].Port = a.Addr().(*net.TCPAddr).Port
	g.Nodes[0].Timeout = 2
	g.Nodes[2].Address = upA
	g.Nodes = append(g.Nodes, Node{ID: "in2", Kind: "tcp", Address: "127.0.0.1", Port: b.Addr().(*net.TCPAddr).Port, Timeout: 7})
	g.Edges = append(g.Edges, Edge{ID: "start2", From: "in2", To: "rule"})
	g.Nodes[1].Code = fmt.Sprintf("if (listenPort === %d || listenPort === %d) return 'pass'", g.Nodes[0].Port, g.Nodes[4].Port)
	save := func(start string, success bool) {
		t.Helper()
		api("PUT", "/canvas", map[string]any{"flow": g, "start": start}, success)
	}
	a.Close()
	save("in", true)
	old := connect(t, addrA)
	expectBytes(t, old, "A")
	g.Nodes[2].Address = upB
	save("in2", false) // 端口被占用，已有监听必须继续使用旧目标。
	expectBytes(t, connect(t, addrA), "A")
	b.Close()
	if _, err := DB.Exec("CREATE TRIGGER fail_write BEFORE INSERT ON canvas BEGIN SELECT RAISE(ABORT, 'test'); END"); err != nil {
		t.Fatal(err)
	}
	save("in2", false)
	expectBytes(t, connect(t, addrA), "A")
	if _, err := DB.Exec("DROP TRIGGER fail_write"); err != nil {
		t.Fatal(err)
	}
	save("in2", true)
	io.WriteString(old, "old")
	expectBytes(t, old, "old")
	for _, addr := range []string{addrA, addrB} {
		expectBytes(t, connect(t, addr), "B")
	}
	var counts map[string]listenerStatus
	if err := json.Unmarshal(api("GET", "/status/all", nil, true), &counts); err != nil || counts["in"].Nodes["rule"].Hits != 4 || counts["in2"].Nodes["rule"].Hits != 1 {
		t.Fatalf("counts %v: %v", counts, err)
	}
	var graph Flow
	if err := json.Unmarshal(api("GET", "/canvas", nil, true), &graph); err != nil || len(graph.Nodes) != 5 {
		t.Fatalf("graph %+v %v", graph, err)
	}
	tr := api("POST", "/test", map[string]any{"flow": g, "entry": "in2", "source": "127.0.0.1"}, true)
	if !bytes.Contains(tr, []byte(upB)) || !bytes.Contains(tr, []byte("start2")) {
		t.Fatal(string(tr))
	}
	first := map[string]any{"id": graph.Nodes[0].ListenerID}
	api("PUT", "/disable", first, true)
	save("", true)
	if board.entry(graph.Nodes[0].ListenerID).Enable {
		t.Fatal("draft restarted listener")
	}
	expectBytes(t, connect(t, addrB), "B")
	api("DELETE", "", first, true)
	closeTestDB()
	if err := initDB(path); err != nil {
		t.Fatal(err)
	}
	if len(board.Nodes) != 4 || len(board.Edges) != 3 {
		t.Fatalf("shared nodes not retained: %+v", board)
	}
	expectBytes(t, connect(t, addrB), "B")
}

func TestDraftCanvas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "draft.db")
	if err := initDB(path); err != nil {
		t.Fatal(err)
	}
	defer closeTestDB()
	api := testAPI(t)
	port := listen(t)
	address := port.Addr().String()
	g := fixedFlow(echo(t, "ok"))
	g.Nodes[0].Address = "127.0.0.1"
	g.Nodes[0].Port = port.Addr().(*net.TCPAddr).Port
	g.Nodes = append(g.Nodes,
		Node{ID: "other", Kind: "tcp", Address: "127.0.0.1"},
		Node{ID: "rule", Kind: "source"},
		Node{ID: "orphan", Kind: "script", Code: "if (", X: 127},
		Node{ID: "blank", Kind: "forward"},
	)
	var pending Edge
	if err := json.Unmarshal([]byte(`{"id":"pending","from":"rule","to":"out","match":null}`), &pending); err != nil {
		t.Fatal(err)
	}
	g.Edges = append(g.Edges, Edge{ID: "start", From: "other", To: "rule"}, pending,
		Edge{ID: "loose", From: "orphan", Match: "custom"})
	save := func(start string, ok bool) {
		t.Helper()
		api("PUT", "/canvas", map[string]any{"flow": g, "start": start}, ok)
	}
	port.Close()
	save("in", true)
	expectBytes(t, connect(t, address), "ok")
	closeTestDB()
	if err := initDB(path); err != nil {
		t.Fatal(err)
	}
	raw := api("GET", "/canvas", nil, true)
	if !bytes.Contains(raw, []byte(`"match":null`)) || !board.Edges[2].pending ||
		board.Edges[3].To != "" || board.Nodes[4].X != 127 || board.Nodes[4].Code != "if (" {
		t.Fatalf("lost draft after restart: %s", raw)
	}
	api("PUT", "/enable", map[string]int64{"id": board.Nodes[2].ListenerID}, false)
	save("other", false)
	if board.Nodes[2].Enable || statuses()["other"].Running {
		t.Fatal("unfinished listener started")
	}
	api("POST", "/test", map[string]any{"entry": "other", "flow": g, "source": "127.0.0.1"}, false)
	g.Nodes[1].Address = ""
	save("", false)
	expectBytes(t, connect(t, address), "ok")

	// 旧接口删除最后一个运行中的入口，独立草稿和已停止入口的下游都要保留。
	api("DELETE", "", map[string]int64{"id": board.Nodes[0].ListenerID}, true)
	if len(board.Nodes) != 5 || len(board.Edges) != 3 || board.Edges[2].ID != "loose" {
		t.Fatalf("delete removed draft: %+v", board)
	}
}

func TestStartConflictKeepsRunningListener(t *testing.T) {
	if err := initDB(filepath.Join(t.TempDir(), "conflict.db")); err != nil {
		t.Fatal(err)
	}
	defer closeTestDB()
	port := listen(t)
	addr := port.Addr().String()
	g := fixedFlow(echo(t, "ok"))
	g.Nodes[0].Address, g.Nodes[0].Port = "127.0.0.1", port.Addr().(*net.TCPAddr).Port
	other := g.Nodes[0]
	other.ID = "running"
	g.Nodes = append(g.Nodes, other)
	g.Edges = append(g.Edges, Edge{ID: "other", From: "running", To: "out"})
	port.Close()
	if err := saveCanvas(*g, "running"); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		network.toggle(board.Nodes[0].ListenerID, true),
		saveCanvas(board.clone().Flow, "in"),
	} {
		if problem, ok := err.(*nodeError); !ok || problem.id != "in" {
			t.Fatalf("expected error on the new listener: %v", err)
		}
	}
	if board.Nodes[0].Enable || !statuses()["running"].Running {
		t.Fatal("failed start changed the running listeners")
	}
	expectBytes(t, connect(t, addr), "ok")
}

func TestMergeLegacy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sqlite.NewXorm(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Sync(new(Forward)); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(fixedFlow("127.0.0.1:9999"))
	for _, f := range []Forward{{Port: 8101, Address: "127.0.0.1:9999"}, {Port: 8102, Graph: string(raw)}} {
		if _, err = db.Insert(&f); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	if err = initDB(path); err != nil {
		t.Fatal(err)
	}
	defer closeTestDB()
	if len(board.Nodes) != 4 || board.Edges[0].To == board.Edges[1].To || board.Nodes[0].Y == board.Nodes[2].Y {
		t.Fatalf("migration merged or overlapped nodes %+v", board)
	}
	if err = saveCanvas(Flow{Nodes: []Node{}, Edges: []Edge{}}, ""); err != nil {
		t.Fatal(err)
	}
	closeTestDB()
	if err = initDB(path); err != nil {
		t.Fatal(err)
	}
	if len(board.Nodes) != 0 {
		t.Fatal("empty canvas imported twice")
	}
}

func TestIndependentToggleAfterBindFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.db")
	if err := initDB(path); err != nil {
		t.Fatal(err)
	}
	defer closeTestDB()
	a, b := listen(t), listen(t)
	addrA, addrB := a.Addr().String(), b.Addr().String()
	saved := canvas{LastID: 2, Flow: Flow{
		Nodes: []Node{
			{ID: "a", Kind: "tcp", ListenerID: 1, Enable: true, Address: "127.0.0.1", Port: a.Addr().(*net.TCPAddr).Port},
			{ID: "b", Kind: "tcp", ListenerID: 2, Enable: true, Address: "127.0.0.1", Port: b.Addr().(*net.TCPAddr).Port},
			{ID: "out", Kind: "forward", Address: echo(t, "ok")},
		},
		Edges: []Edge{{ID: "one", From: "a", To: "out"}, {ID: "two", From: "b", To: "out"}},
	}}
	if err := saved.persist(); err != nil {
		t.Fatal(err)
	}
	closeTestDB()
	a.Close()
	if err := initDB(path); err != nil {
		t.Fatal(err)
	}
	api := testAPI(t)
	expectBytes(t, connect(t, addrA), "ok")
	if statuses()["b"].Error == "" {
		t.Fatal("missing binding failure")
	}
	api("PUT", "/disable", map[string]int{"id": 1}, true)
	if statuses()["a"].Running {
		t.Fatal("other listener still running")
	}
	b.Close()
	api("PUT", "/enable", map[string]int{"id": 1}, true)
	if statuses()["b"].Running {
		t.Fatal("unrelated listener restarted")
	}
	api("PUT", "/enable", map[string]int{"id": 2}, true)
	expectBytes(t, connect(t, addrB), "ok")
	targets := map[string]*step{}
	for _, p := range *network.active.Load() {
		targets[p.entry.ID] = p.entry.fallback.to
	}
	if targets["a"] == nil || targets["a"] != targets["b"] {
		t.Fatal("toggle detached the shared target")
	}
}
