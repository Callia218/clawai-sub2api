package main

import (
	"encoding/json"
	"fmt"
	"slices"
)

func init() { stages["prepare"] = prepare; stages["exercise"] = exercise }
func selection(label string, k keyRecord, ids ...int64) {
	require(len(ids) > 0 && k.GroupID == ids[0] && slices.Equal(k.GroupIDs, ids), "%s: group_id=%d, group_ids=%v, want %v", label, k.GroupID, k.GroupIDs, ids)
}
func writeKey(jwt string, orig keyRecord, changes map[string]any) keyRecord {
	var got keyRecord
	api("PUT", keyPath(orig.ID), jwt, changes, &got)
	sameKey("edit", got, orig)
	return got
}
func deniedGrant(method, path, jwt string) {
	r := httpCall(method, path, jwt, map[string]any{"name": "unauthorized-grant-control", "group_ids": []int{groupA, groupD}})
	r.checkStatus("unauthorized group grant", 403)
	var env envelope
	require(json.Unmarshal(r.body, &env) == nil && env.Reason == "GROUP_NOT_ALLOWED", "unauthorized group grant did not return GROUP_NOT_ALLOWED")
}
func prepare() {
	s := loadState()
	jwt := login()
	up := startUpstreams("prepare")
	defer up.close()
	var available []struct{ ID int64 }
	api("GET", "/api/v1/groups/available", jwt, nil, &available)
	var ids []int64
	for _, g := range available {
		ids = append(ids, g.ID)
	}
	require(slices.Contains(ids, groupA) && slices.Contains(ids, groupB) && slices.Contains(ids, groupC) && !slices.Contains(ids, groupD), "fixture grants are not A/B/C only")
	api("POST", keysPath, jwt, map[string]any{"name": "multigroup-original", "group_ids": []int{groupA, groupB}, "quota": 1.0}, &s.Multi)
	k := s.Multi
	require(k.ID > 0 && k.ID != s.Legacy.ID && k.Key != "" && k.Key != s.Legacy.Key, "new key identity invalid")
	selection("create", k, groupA, groupB)
	require(sql("SELECT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='api_keys' AND column_name='group_ids')") == "t", "candidate omitted the selection storage migration")
	stored := sql(fmt.Sprintf("SELECT group_id||'/'||COALESCE(group_ids::text,'SQL NULL') FROM api_keys WHERE user_id=5000 AND id=%d", k.ID))
	require(stored == "5101/[5101, 5102]", "create returned [A,B] but PostgreSQL fixture key %d stores %s", k.ID, stored)
	selection("first get (SQL already verified)", lookup(jwt, k), groupA, groupB)
	assertModels("created key", k.Key, models[0], models[1])
	passed("create: key id=%d primary=%d and explicit [A,B]; warm /v1/models exactly A+B", k.ID, k.GroupID)
	// Exercise a real membership change with a warm auth/catalog cache, not just a no-op edit.
	selection("edit to A,C", writeKey(jwt, k, map[string]any{"group_ids": []int{groupA, groupC}}), groupA, groupC)
	assertModels("after replacement", k.Key, models[0], models[2])
	infer(k.Key, 1).checkStatus("B after it was unselected", 404)
	up.countsAre([4]int{})
	passed("edit: replaced B with authorized C on same key; warm catalog A+C, removed B rejected without forwarding")
	// B has a larger numeric ID: sorting a persisted selection would silently change its default.
	selection("reverse the default", writeKey(jwt, k, map[string]any{"group_ids": []int{groupB, groupA}}), groupB, groupA)
	selection("reloaded reverse order", lookup(jwt, k), groupB, groupA)
	selection("restore A,B", writeKey(jwt, k, map[string]any{"group_ids": []int{groupA, groupB}}), groupA, groupB)
	selection("metadata-only edit", writeKey(jwt, k, map[string]any{"name": "edited-and-reloaded"}), groupA, groupB)
	got := lookup(jwt, k)
	require(got.Name == "edited-and-reloaded", "renamed key not reloaded")
	selection("named key", got, groupA, groupB)
	selection("list after edit", listed(jwt, k), groupA, groupB)
	assertModels("restored", k.Key, models[0], models[1])
	passed("edit/reload: restored [A,B], metadata-only edit preserved it, GET/list returned original key and id")
	deniedGrant("POST", keysPath, jwt)
	deniedGrant("PUT", keyPath(k.ID), jwt)
	got = lookup(jwt, k)
	selection("after denied grant", got, groupA, groupB)
	require(got.Name == "edited-and-reloaded" && len(listing(jwt)) == 2, "denied grant changed a key")
	up.countsAre([4]int{})
	saveState(s)
	passed("authorization: denied A+D create/edit (403 GROUP_NOT_ALLOWED), neither extra key nor partial mutation")
	for _, probe := range []struct{ method, path string }{{"POST", keysPath}, {"PUT", keyPath(k.ID)}} {
		r := httpCall(probe.method, probe.path, jwt, map[string]any{"name": "empty-selection-control", "group_ids": []int{}})
		r.checkStatus("explicit empty group_ids "+probe.method, 400, 422)
	}
	got = lookup(jwt, k)
	selection("after empty selection rejection", got, groupA, groupB)
	require(got.Name == "edited-and-reloaded" && len(listing(jwt)) == 2, "empty selection partially mutated key state")
	assertModels("after empty selection rejection", k.Key, models[0], models[1])
	up.countsAre([4]int{})
	passed("validation: explicit empty group_ids create/edit rejected; no unbound key, no change to original selection")
}
func exercise() {
	s := loadState()
	jwt := login()
	k := lookup(jwt, s.Multi)
	up := startUpstreams("candidate")
	defer up.close()
	require(k.Name == "edited-and-reloaded", "cold name mismatch")
	selection("cold get", k, groupA, groupB)
	selection("cold list", listed(jwt, k), groupA, groupB)
	assertModels("cold new key", k.Key, models[0], models[1])
	up.countsAre([4]int{})
	passed("cold reload: new app process and empty Redis read [A,B] from PostgreSQL; catalog exactly A+B and no upstream hit")
	// The request payloads contain only a model, never a group override or target account.
	up.requireOverlap()
	start := make(chan struct{})
	responses := make([]chan result, 2)
	for i := range responses {
		responses[i] = make(chan result, 1)
		go func(i int) { <-start; responses[i] <- infer(k.Key, i) }(i)
	}
	close(start)
	observed := [2]result{<-responses[0], <-responses[1]}
	for i, r := range observed {
		s.Receipts = append(s.Receipts, accepted(r, k.ID, i))
	}
	up.didOverlap()
	up.countsAre([4]int{1, 1, 0, 0})
	passed("concurrent /v1/messages: same key id=%d, two distinct authenticated upstreams overlapped; exactly one forward to A and B", k.ID)
	infer(k.Key, 2).checkStatus("C granted to user but unselected on key", 404)
	infer(k.Key, 3).checkStatus("D never granted", 404)
	up.countsAre([4]int{1, 1, 0, 0})
	passed("denials: C (granted/unselected) and D (ungranted) both rejected, no forward to any listener")
	// Simulate an administrator removing a grant while the credential is already hot.
	require(sql("DELETE FROM user_allowed_groups WHERE user_id=5000 AND group_id=5102 RETURNING group_id") == "5102", "revocation fixture missing")
	assertModels("revoked B", k.Key, models[0])
	infer(k.Key, 1).checkStatus("revoked B", 403, 404)
	up.countsAre([4]int{1, 1, 0, 0})
	passed("revocation: warm multi-group key no longer lists or forwards B after its grant was removed")
	legacy := lookup(jwt, s.Legacy)
	require(legacy.GroupID == groupA, "legacy primary changed on upgrade")
	assertModels("old scalar key on new binary", legacy.Key, models[0])
	s.Receipts = append(s.Receipts, accepted(infer(legacy.Key, 0), legacy.ID, 0))
	up.countsAre([4]int{2, 1, 0, 0})
	passed("legacy on new version: original pre-upgrade id/key lists A and forwards only the A request")
	saveState(s)
	verifyLedger(s)
	passed("accounting: one correlation-matched row per HTTP receipt, correct groups/accounts, token prices, multipliers, costs, key quotas and user balance")
}
