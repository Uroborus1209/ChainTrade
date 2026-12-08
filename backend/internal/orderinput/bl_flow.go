package orderinput

import (
	"encoding/json"
	"math"
	"strings"
)

func isFlow(method string) bool {
	switch method {
	case "ProposeBLTransfer", "AcceptBLTransfer", "RejectBLTransfer", "WithdrawBLTransfer", "RequestBLSurrender", "ApproveBLSurrender", "RejectBLSurrender", "WithdrawBLSurrender":
		return true
	}
	return false
}
func BuildBLFlow(method, order, bl, app string, raw []byte) (string, []byte, error) {
	if !isFlow(method) || !id.MatchString(order) || !id.MatchString(bl) {
		return "", nil, ErrInvalid
	}
	transfer := strings.Contains(method, "BLTransfer")
	create := method == "ProposeBLTransfer" || method == "RequestBLSurrender"
	field := "surrender_id"
	if transfer {
		field = "transfer_id"
	}
	keys := []string{"request_id", "expected_revision", "reason"}
	if create {
		keys = append(keys, field)
	} else {
		keys = append(keys, "expected_application_revision")
	}
	if method == "ProposeBLTransfer" {
		keys = append(keys, "to_holder_id")
	}
	m, e := object(raw, keys)
	if e != nil {
		return "", nil, e
	}
	req := getString(m, "request_id")
	if create {
		app = getString(m, field)
	}
	rev := integer(m, "expected_revision")
	if !id.MatchString(req) || !id.MatchString(app) || rev < 1 || rev == math.MaxInt64 || !reason(m, "reason", strings.HasPrefix(method, "Reject") || strings.HasPrefix(method, "Withdraw")) {
		return "", nil, ErrInvalid
	}
	out := map[string]any{"request_id": req, "order_id": order, "bl_id": bl, field: app, "expected_revision": rev, "reason": getString(m, "reason")}
	if !create {
		n := integer(m, "expected_application_revision")
		if n != 1 {
			return "", nil, ErrInvalid
		}
		out["expected_application_revision"] = n
	}
	if method == "ProposeBLTransfer" {
		to := getString(m, "to_holder_id")
		if !id.MatchString(to) {
			return "", nil, ErrInvalid
		}
		out["to_holder_id"] = to
	}
	b, e := json.Marshal(out)
	return req, b, e
}
