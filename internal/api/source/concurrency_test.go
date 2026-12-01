package source_test

import (
	"fmt"
	"sort"
	"strconv"
	"sync"
	"testing"

	"ofertas/internal/api/apitest"
)

// parallelAdds sends the adds at once, one per client with its handle, and returns the statuses, sorted, and the
// messages of the rejections.
// parallelAdds sends one add per client the statuses, sorted, and the bodies of the rejections.
func parallelAdds(clients []*apitest.Client, handles []string) ([]int, []string) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	var statuses []int
	var messages []string
	for i := range clients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var out errorBody
			status := clients[i].DoRaw("POST", "/api/sources", map[string]string{"handle": handles[i]}, &out)
			mu.Lock()
			defer mu.Unlock()
			statuses = append(statuses, status)
			if status != 201 {
				messages = append(messages, out.Error.Message)
			}
		}()
	}
	wg.Wait()
	sort.Ints(statuses)
	return statuses, messages
}

func TestTwoAddsOfTheSameNewChannel(t *testing.T) {
	app, ana := newApp(t)
	app.AddChannel("canal_novo")
	statuses, messages := parallelAdds([]*apitest.Client{ana, ana}, []string{"canal_novo", "canal_novo"})
	for _, s := range statuses {
		if s != 201 && s != 409 {
			t.Fatalf("statuses = %v, want only 201 and 409, never a 500", statuses)
		}
	}
	if statuses[0] != 201 {
		t.Fatalf("statuses = %v, want one 201", statuses)
	}
	for _, m := range messages {
		if m != msgAlready {
			t.Errorf("the rejected add said %q, want %q", m, msgAlready)
		}
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM user_sources us JOIN sources s ON s.id = us.source_id WHERE s.handle = 'canal_novo'`); n != 1 {
		t.Errorf("%d follows of the channel, want 1", n)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM sources WHERE handle = 'canal_novo'`); n != 1 {
		t.Errorf("%d catalog rows, want 1", n)
	}
}

func TestTwoPeopleAddTheSameNewChannel(t *testing.T) {
	app, ana := newApp(t)
	bia := app.SecondUser()
	app.AddChannel("canal_novo")
	statuses, _ := parallelAdds([]*apitest.Client{ana, bia}, []string{"canal_novo", "canal_novo"})
	if statuses[0] != 201 || statuses[1] != 201 {
		t.Errorf("statuses = %v, want both 201", statuses)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM sources WHERE handle = 'canal_novo'`); n != 1 {
		t.Errorf("%d catalog rows, want 1", n)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM user_sources us JOIN sources s ON s.id = us.source_id WHERE s.handle = 'canal_novo'`); n != 2 {
		t.Errorf("%d follows, want 2", n)
	}
}

func TestParallelAddsAtFourteenFollowedHoldTheLimit(t *testing.T) {
	app, ana := newApp(t)
	app.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 9)
		INSERT INTO sources (kind, name, handle) SELECT 'telegram', 'c' || i, 'canal_' || i || '_x' FROM n`)
	app.Exec(`INSERT INTO user_sources (user_id, source_id) SELECT ?, id FROM sources WHERE id > 5`, ana.User.ID) // 5 + 9 = 14
	clients := make([]*apitest.Client, 6)
	handles := make([]string, 6)
	for i := range clients {
		clients[i], handles[i] = ana, fmt.Sprintf("novo_%02d", i)
		app.AddChannel(handles[i])
	}
	statuses, messages := parallelAdds(clients, handles)
	if statuses[0] != 201 || statuses[1] != 409 || statuses[len(statuses)-1] != 409 {
		t.Fatalf("statuses = %v, want one 201 and the rest 409", statuses)
	}
	for _, m := range messages {
		if m != msgTooMany {
			t.Errorf("message = %q, want %q", m, msgTooMany)
		}
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM user_sources WHERE user_id = `+strconv.FormatInt(ana.User.ID, 10)); n != 15 {
		t.Errorf("%d follows, want the limit of 15 held", n)
	}
}

func TestParallelAddsAtCatalogLimitHoldIt(t *testing.T) {
	app, ana := newApp(t)
	bia := app.SecondUser()
	app.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 194)
		INSERT INTO sources (kind, name, handle) SELECT 'telegram', 'c' || i, 'canal_' || i || '_x' FROM n`)
	followAll(app, 6, 199) // 5 shipped + 194 followed by others = 199 in the catalog
	app.AddChannel("novo_a")
	app.AddChannel("novo_b")
	statuses, messages := parallelAdds([]*apitest.Client{ana, bia}, []string{"novo_a", "novo_b"})
	if statuses[0] != 201 || statuses[1] != 409 {
		t.Fatalf("statuses = %v, want one 201 and one 409", statuses)
	}
	if len(messages) != 1 || messages[0] != msgCatalogFull {
		t.Errorf("messages = %q, want %q", messages, msgCatalogFull)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(DISTINCT source_id) FROM user_sources`); n != 200 {
		t.Errorf("%d followed channels, want the limit of 200 held", n)
	}
}
