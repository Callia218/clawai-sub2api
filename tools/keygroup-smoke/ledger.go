package main

import (
	"fmt"
	"strings"
	"time"
)

// This code never invokes application billing or writes an accounting row. Fixed
// expected dollars are worked independently from the seed and the 1,000/100 wire tokens.
func verifyLedger(s privateState) {
	var values []string
	for _, r := range s.Receipts {
		require(safeWord.MatchString(r.RequestID) && safeWord.MatchString(r.Model), "invalid receipt")
		card := "1.5,0.010,0.002,0.012,0.018" // A: (1000*0.000010 + 100*0.000020)*1.5
		if r.GroupID == groupB {
			card = "2.5,0.030,0.005,0.035,0.0875"
		} // B: (1000*0.000030 + 100*0.000050)*2.5
		require(r.GroupID == groupA || r.GroupID == groupB, "unexpected paid group")
		values = append(values, fmt.Sprintf("('client:%s',%d,%d,%d,'%s',1000,100,%s)", r.RequestID, r.KeyID, r.GroupID, r.AccountID, r.Model, card))
	}
	require(len(values) > 0, "no positive receipts")
	until(15*time.Second, func() bool {
		return sql(fmt.Sprintf("SELECT count(*) >= %d FROM usage_logs WHERE user_id=5000", len(values))) == "t"
	}, "committed usage rows")
	const cols = "request_id,api_key_id,group_id,account_id,model,input_tokens,output_tokens,rate_multiplier,input_cost,output_cost,total_cost,actual_cost"
	query := "WITH expected(" + cols + ") AS (VALUES " + strings.Join(values, ",") + "), actual AS (SELECT " + cols + " FROM usage_logs WHERE user_id=5000), diff AS ((SELECT * FROM expected EXCEPT ALL SELECT * FROM actual) UNION ALL (SELECT * FROM actual EXCEPT ALL SELECT * FROM expected)) " +
		"SELECT NOT EXISTS(SELECT 1 FROM diff) AND (SELECT balance FROM users WHERE id=5000)=10-(SELECT sum(actual_cost) FROM expected) AND NOT EXISTS(SELECT 1 FROM api_keys k WHERE user_id=5000 AND deleted_at IS NULL AND k.quota_used <> COALESCE((SELECT sum(actual_cost) FROM expected WHERE api_key_id=k.id),0))"
	summary := sql("SELECT api_key_id||'/'||group_id||'/'||account_id||' '||model||' tokens='||input_tokens||'+'||output_tokens||' x'||trim_scale(rate_multiplier)||' cost='||trim_scale(input_cost)||'+'||trim_scale(output_cost)||' -> '||trim_scale(actual_cost)||' rows='||count(*) FROM usage_logs WHERE user_id=5000 GROUP BY api_key_id,group_id,account_id,model,input_tokens,output_tokens,rate_multiplier,input_cost,output_cost,actual_cost ORDER BY api_key_id,group_id")
	balance := sql("SELECT trim_scale(balance) FROM users WHERE id=5000")
	require(sql(query) == "t", "ledger/charge mismatch: balance=%s; observed key/group/account rows: %s", balance, summary)
	fmt.Printf("SQL key/group/account: %s; balance=%s\n", strings.ReplaceAll(summary, "\n", " | "), balance)
}
