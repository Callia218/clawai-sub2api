// A black-box acceptance client. It has no app imports and no non-standard dependencies.
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

//go:embed seed.sql
var seedSQL string

const endpoint = "http://127.0.0.1:8080"
const statePath = "/tmp/keygroup-smoke-private.json"
const keysPath = "/api/v1/keys"
const (
	groupA = 5101
	groupB = 5102
	groupC = 5103
	groupD = 5104
)

var models = [4]string{"keygroup-model-a", "keygroup-model-b", "keygroup-model-c", "keygroup-model-d"}
var client = &http.Client{Timeout: 18 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var safeWord = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
var stages = map[string]func(){"baseline": baseline, "rollback": rollback}

type keyRecord struct {
	ID       int64   `json:"id"`
	UserID   int64   `json:"user_id"`
	Key      string  `json:"key"`
	Name     string  `json:"name"`
	GroupID  int64   `json:"group_id"`
	GroupIDs []int64 `json:"group_ids"`
}
type privateState struct {
	Legacy, Multi keyRecord
	Receipts      []receipt
}
type receipt struct {
	RequestID, Model   string
	GroupID, AccountID int
	KeyID              int64
}
type result struct {
	status    int
	body      []byte
	requestID string
	err       error
}
type envelope struct {
	Code   *int            `json:"code"`
	Data   json.RawMessage `json:"data"`
	Reason string          `json:"reason"`
}
type note string // explicitly sanitized assertion, safe to print
func require(ok bool, msg string, args ...any) {
	if !ok {
		panic(note(fmt.Sprintf(msg, args...)))
	}
}
func passed(msg string, args ...any) { fmt.Printf("PASS "+msg+"\n", args...) }
func main()                          { os.Exit(run()) }
func run() (exit int) {
	defer func() {
		if p := recover(); p != nil {
			if msg, ok := p.(note); ok {
				fmt.Fprintln(os.Stderr, "FAIL", msg)
			} else {
				fmt.Fprintln(os.Stderr, "FAIL unexpected fixture error (raw state omitted)")
			}
			exit = 1
		}
	}()
	require(len(os.Args) == 2, "one fixture stage required")
	_, err := os.Stat("/.dockerenv")
	require(err == nil && os.Getenv("KEYGROUP_SMOKE_FIXTURE") == "1", "driver accepts only its Docker fixture")
	ifs, err := net.Interfaces()
	require(err == nil && len(ifs) == 1 && ifs[0].Flags&net.FlagLoopback != 0, "refusing a non-loopback network namespace")
	switch stage := os.Args[1]; stage {
	case "ready-db":
		until(45*time.Second, func() bool {
			v, e := sqlOutput("SELECT current_database()||':'||current_user")
			return e == nil && v == "keygroup_smoke:keygroup_smoke"
		}, "owned PostgreSQL readiness")
	case "ready":
		until(90*time.Second, func() bool {
			r := httpCall("GET", "/health", "", nil)
			var v struct{ Status string }
			return r.err == nil && r.status == 200 && json.Unmarshal(r.body, &v) == nil && v.Status == "ok"
		}, "application /health")
	case "seed":
		require(sql("SELECT current_database()||':'||current_user") == "keygroup_smoke:keygroup_smoke", "wrong database")
		sql(seedSQL)
		passed("seed: regular funded user, four isolated account/group pairs, grants A/B/C; D ungranted")
	case "ledger", "final-ledger":
		s := loadState()
		n := 4
		if stage == "final-ledger" {
			n = 5
		}
		require(len(s.Receipts) == n, "expected %d recorded successes, got %d", n, len(s.Receipts))
		verifyLedger(s)
		passed("%s: durable usage, quota and balance checked after app and workers stopped", stage)
	default:
		f := stages[stage]
		require(f != nil, "unknown fixture stage")
		f()
	}
	return 0
}
func until(timeout time.Duration, predicate func() bool, what string) {
	deadline := time.Now().Add(timeout)
	for {
		if predicate() {
			return
		}
		require(time.Now().Before(deadline), "timeout waiting for %s", what)
		time.Sleep(120 * time.Millisecond)
	}
}
func sqlOutput(query string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "psql", "-X", "-w", "-qAt", "-v", "ON_ERROR_STOP=1", "-v", "VERBOSITY=sqlstate", "-h", "127.0.0.1", "-p", "5432", "-U", "keygroup_smoke", "-d", "keygroup_smoke")
	cmd.Stdin = strings.NewReader(query)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		code := regexp.MustCompile(`(?:ERROR|FATAL):\s+([0-9A-Z]{5})\b`).FindStringSubmatch(stderr.String())
		state := "unavailable"
		if len(code) == 2 {
			state = code[1]
		}
		return "", fmt.Errorf("psql failed (SQLSTATE %s)", state)
	}
	return strings.TrimSpace(string(out)), nil
}
func sql(query string) string { v, e := sqlOutput(query); require(e == nil, "%v", e); return v }
func loadState() privateState {
	var v privateState
	b, e := os.ReadFile(statePath)
	require(e == nil && json.Unmarshal(b, &v) == nil, "fixture state unavailable")
	return v
}
func saveState(s privateState) {
	b, e := json.Marshal(s)
	require(e == nil && os.WriteFile(statePath, b, 0600) == nil, "cannot store private fixture state")
}
func httpCall(method, path, token string, payload any) result {
	var body []byte
	var e error
	if payload != nil {
		body, e = json.Marshal(payload)
		if e != nil {
			return result{err: e}
		}
	}
	req, e := http.NewRequest(method, endpoint+path, bytes.NewReader(body))
	if e != nil {
		return result{err: e}
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		if strings.HasPrefix(path, "/v1/") {
			req.Header.Set("x-api-key", token)
			req.Header.Set("anthropic-version", "2023-06-01")
		} else {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}
	resp, e := client.Do(req)
	if e != nil {
		return result{err: e}
	}
	defer resp.Body.Close()
	data, e := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	return result{resp.StatusCode, data, resp.Header.Get("X-Client-Request-ID"), e}
}

// Never print raw HTTP responses: even an unexpected 200 can contain a full key or JWT.
func (r result) checkStatus(label string, expected ...int) {
	var why struct {
		Reason string
		Error  struct{ Type string }
	}
	_ = json.Unmarshal(r.body, &why)
	safe := why.Reason
	if safe == "" {
		safe = why.Error.Type
	}
	if !safeWord.MatchString(safe) {
		safe = "not-exposed"
	}
	require(r.err == nil, "%s: HTTP transport failure", label)
	require(slices.Contains(expected, r.status), "%s: HTTP %d (%s), want %v", label, r.status, safe, expected)
}
func api(method, path, token string, in, out any) {
	r := httpCall(method, path, token, in)
	r.checkStatus(method+" "+path, 200, 201)
	var env envelope
	require(json.Unmarshal(r.body, &env) == nil && env.Code != nil && *env.Code == 0, "%s %s: no success envelope", method, path)
	if out != nil {
		require(json.Unmarshal(env.Data, out) == nil, "%s %s: data shape mismatch", method, path)
	}
}
func login() string {
	var v struct {
		Token string `json:"access_token"`
		User  struct {
			ID   int64
			Role string
		}
	}
	api("POST", "/api/v1/auth/login", "", map[string]string{"email": "keygroup-user@example.invalid", "password": sql("SELECT password FROM keygroup_smoke_login")}, &v)
	require(v.User.ID == 5000 && v.User.Role == "user" && v.Token != "", "regular-user login failed")
	return v.Token
}
func keyPath(id int64) string { return fmt.Sprintf("%s/%d", keysPath, id) }
func sameKey(label string, got, orig keyRecord) {
	require(got.ID == orig.ID && got.Key != "" && got.Key == orig.Key && got.UserID == 5000, "%s: original credential/id did not round-trip", label)
}
func lookup(token string, orig keyRecord) keyRecord {
	var k keyRecord
	api("GET", keyPath(orig.ID), token, nil, &k)
	sameKey("lookup", k, orig)
	return k
}
func listing(token string) []keyRecord {
	var p struct {
		Items []keyRecord
		Total int
	}
	api("GET", keysPath, token, nil, &p)
	require(len(p.Items) == p.Total, "incomplete fixture key list")
	return p.Items
}
func listed(token string, orig keyRecord) keyRecord {
	for _, k := range listing(token) {
		if k.ID == orig.ID {
			sameKey("list", k, orig)
			return k
		}
	}
	panic(note("key not in list"))
}
func assertModels(label, key string, expected ...string) {
	r := httpCall("GET", "/v1/models", key, nil)
	r.checkStatus(label+" /v1/models", 200)
	var v struct {
		Data []struct {
			ID string `json:"id"`
		}
	}
	require(json.Unmarshal(r.body, &v) == nil && v.Data != nil, "%s: invalid model list", label)
	var actual []string
	for _, m := range v.Data {
		actual = append(actual, m.ID)
	}
	slices.Sort(actual)
	want := slices.Clone(expected)
	slices.Sort(want)
	require(slices.Equal(actual, want), "%s: model list %v, want %v", label, actual, want)
}
func baseline() {
	jwt := login()
	s := privateState{}
	api("POST", keysPath, jwt, map[string]any{"name": "scalar-from-before-upgrade", "group_id": groupA, "quota": 1.0}, &s.Legacy)
	require(s.Legacy.ID > 0 && s.Legacy.Key != "" && s.Legacy.GroupID == groupA && s.Legacy.GroupIDs == nil, "baseline must be a pre-multigroup binary with the old scalar API")
	k := lookup(jwt, s.Legacy)
	require(k.GroupID == groupA && listed(jwt, k).GroupID == groupA, "baseline scalar get/list")
	passed("baseline: original binary created legacy key id=%d via scalar group_id=%d", k.ID, k.GroupID)
	// This is a negative control, not a proposed behavior for the new app.
	r := httpCall("POST", keysPath, jwt, map[string]any{"name": "old-negative-control", "group_ids": []int{groupA, groupB}})
	r.checkStatus("old group_ids negative control", 200, 201, 400, 403, 422)
	if r.status < 300 {
		var env envelope
		var old keyRecord
		require(json.Unmarshal(r.body, &env) == nil && json.Unmarshal(env.Data, &old) == nil && old.ID > 0 && len(old.GroupIDs) == 0, "baseline unexpectedly supports multi-group creation")
		api("DELETE", keyPath(old.ID), jwt, nil, nil)
	}
	passed("baseline: old binary does not round-trip group_ids (HTTP %d negative control)", r.status)
	up := startUpstreams("baseline")
	defer up.close()
	assertModels("baseline", k.Key, models[0])
	s.Receipts = append(s.Receipts, accepted(infer(k.Key, 0), k.ID, 0))
	up.countsAre([4]int{1, 0, 0, 0})
	saveState(s)
	verifyLedger(s)
	passed("baseline: legacy /v1/models, one A forward and exact PostgreSQL charge")
}
func rollback() {
	s := loadState()
	jwt := login()
	k := lookup(jwt, s.Legacy)
	m := listed(jwt, s.Multi)
	require(k.GroupID == groupA && m.GroupID == groupA && k.GroupIDs == nil && m.GroupIDs == nil, "rollback not reading scalar view")
	assertModels("rollback legacy", k.Key, models[0])
	assertModels("rollback multi becomes primary-only", m.Key, models[0])
	up := startUpstreams("rollback")
	defer up.close()
	s.Receipts = append(s.Receipts, accepted(infer(k.Key, 0), k.ID, 0))
	up.countsAre([4]int{1, 0, 0, 0})
	saveState(s)
	verifyLedger(s)
	passed("rollback: original binary read migrated DB, kept old key usable, treated new key as primary-only")
}
