package chain

import (
	"context"
	"encoding/json"
	"errors"

	"cross_border_trade_app/internal/accounts"
)

func AuthChecker(m *Manager) accounts.Checker {
	return func(ctx context.Context, a accounts.Account) error {
		raw, e := m.Caller(ctx, a.Username)
		if e != nil {
			if errors.Is(e, ErrBinding) || errors.Is(e, ErrDisabled) {
				return accounts.ErrChainDenied
			}
			return accounts.ErrChainUnavailable
		}
		var x Caller
		if json.Unmarshal(raw, &x) != nil {
			return accounts.ErrChainUnavailable
		}
		i := x.Identity
		if !x.Registered || !i.Enabled || x.Address != a.Address || x.Org != a.Org || x.NativeRole != a.NativeRole || i.ID != a.IdentityID || i.Role != a.Role || i.Address != a.Address || i.Org != a.Org {
			return accounts.ErrChainDenied
		}
		return nil
	}
}
