package main

import (
	"context"
	"cross_border_trade_app/internal/chain"
	"cross_border_trade_app/internal/config"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
)

type Result struct {
	Check  string `json:"check"`
	Role   string `json:"role"`
	Count  int    `json:"count"`
	Status string `json:"status"`
}

func verify(c config.Config, emit func(Result)) (err error) {
	m := chain.New(c.Bindings, chain.SDKFactory, true)
	defer func() { err = errors.Join(err, m.Close()) }()
	ctx := context.Background()
	pass := func(check, role string, n int) { emit(Result{check, role, n, "PASS"}) }
	fail := func(check, role string, e error) error { return fmt.Errorf("%s/%s: %w", check, role, e) }
	for _, r := range config.Roles {
		raw, e := m.Caller(ctx, r)
		if e != nil {
			return fail("caller", r, e)
		}
		var x chain.Caller
		if json.Unmarshal(raw, &x) != nil || x.Identity != c.Baseline.Identities[r] {
			return fail("caller", r, chain.ErrBinding)
		}
		pass("caller", r, 1)
		raw, e = m.Info(ctx, r)
		if e != nil {
			return fail("info", r, e)
		}
		if !config.EqualJSON(raw, []byte(`{"contract_name":"CrossBorderTradeContractR1","version":"1.1.1","stage":"trade_settlement_and_order_completion"}`)) {
			return fail("info", r, chain.ErrProtocol)
		}
		pass("info", r, 1)
		raw, e = m.Identity(ctx, r, c.Bindings[r].Identity.ID)
		if e != nil {
			return fail("self", r, e)
		}
		expect, _ := json.Marshal(c.Baseline.Identities[r])
		if !config.EqualJSON(raw, expect) {
			return fail("self", r, chain.ErrBinding)
		}
		pass("self", r, 1)
	}
	for _, r := range config.TradeRoles {
		exp := c.Baseline.Orders[r]
		seen := map[string]bool{}
		cursors := map[string]bool{}
		cursor := ""
		pages := 0
		for {
			pages++
			if pages > 150 {
				return fail("list", r, chain.ErrProtocol)
			}
			p, e := m.List(ctx, r, cursor, 20)
			if e != nil {
				return fail("list", r, e)
			}
			for _, raw := range p.Items {
				var o struct {
					ID string `json:"order_id"`
				}
				if json.Unmarshal(raw, &o) != nil || seen[o.ID] || !config.EqualJSON(raw, exp[o.ID]) {
					return fail("list", r, chain.ErrProtocol)
				}
				seen[o.ID] = true
			}
			if !p.HasMore {
				break
			}
			if cursors[p.NextCursor] {
				return fail("list cursor", r, chain.ErrProtocol)
			}
			cursors[p.NextCursor] = true
			cursor = p.NextCursor
		}
		if len(seen) != len(exp) {
			return fail("list count", r, chain.ErrProtocol)
		}
		pass("list", r, len(seen))
	}
	for _, id := range []string{"ORDER-3N3-005", "ORDER-3N3-002", "ORDER-3N3-001", "ORDER-3N6-C2-MAIN"} {
		raw, e := m.Order(ctx, "exporter", id)
		if e != nil {
			return fail("order", id, e)
		}
		if !config.EqualJSON(raw, c.Baseline.Orders["exporter"][id]) {
			return fail("order", id, chain.ErrProtocol)
		}
		pass("order", id, 1)
	}
	for _, r := range config.Roles[1:] {
		for _, id := range []string{"ADMIN-001", "7B-NONEXISTENT-IDENTITY"} {
			_, e := m.Identity(ctx, r, id)
			var b *chain.BusinessError
			if errors.As(e, &b) && b.Code == "ERR_PERMISSION_DENIED" {
				pass("privacy_code", r, 1)
			} else if errors.Is(e, chain.ErrTransport) || errors.Is(e, chain.ErrRejected) {
				return fail("privacy structured response unavailable", r, e)
			} else {
				return fail("privacy", r, fmt.Errorf("unexpected response: %v", e))
			}
		}
	}
	return nil
}
func main() {
	s := flag.String("snapshot", "", "verified frozen snapshot")
	d := flag.String("sdk-dir", "", "absolute CMC config directory")
	flag.Parse()
	if strings.TrimSpace(*s) == "" || strings.TrimSpace(*d) == "" {
		fmt.Fprintln(os.Stderr, "required local paths")
		os.Exit(1)
	}
	c, e := config.Load(*s, *d)
	if e == nil {
		e = verify(c, func(r Result) { _ = json.NewEncoder(os.Stdout).Encode(r) })
	}
	if e != nil {
		fmt.Fprintln(os.Stderr, "verification blocked:", e)
		os.Exit(1)
	}
	fmt.Println(`{"result":"PASS","new_transactions":0}`)
}
