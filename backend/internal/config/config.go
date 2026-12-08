package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const Contract = "CrossBorderTradeContractR1"
const Version = "1.1.1"
const Address = "f6d93935eb63795a9d774139e163ea01e05fadbb"
const SnapshotHash = "a11f9a48487e885640a0f4f489ecd90677f572228a9133966ab58a9520f776f7"

var Roles = []string{"admin", "exporter", "importer", "carrier", "bank", "customs", "inspector"}
var TradeRoles = []string{"exporter", "importer", "carrier", "bank"}

type Identity struct {
	ID        string `json:"identity_id"`
	Address   string `json:"address"`
	Org       string `json:"org_id"`
	Role      string `json:"role"`
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}
type Snapshot struct {
	Identities map[string]Identity                   `json:"identities"`
	Orders     map[string]map[string]json.RawMessage `json:"orders"`
}
type Binding struct {
	Identity   Identity
	NativeRole string
	Path       string
}
type Config struct {
	Bindings map[string]Binding
	Baseline Snapshot
}

func Load(snapshot, cfgDir string) (Config, error) {
	var c Config
	if !filepath.IsAbs(cfgDir) || !filepath.IsAbs(snapshot) {
		return c, errors.New("absolute local paths required")
	}
	raw, e := os.ReadFile(snapshot)
	if e != nil {
		return c, e
	}
	h := sha256.Sum256(raw)
	if hex.EncodeToString(h[:]) != SnapshotHash {
		return c, errors.New("baseline hash mismatch")
	}
	if e = json.Unmarshal(raw, &c.Baseline); e != nil {
		return c, e
	}
	c.Bindings = make(map[string]Binding)
	seen := map[string]bool{}
	orgs := map[string]int{"admin": 1, "exporter": 1, "importer": 2, "carrier": 3, "bank": 4, "customs": 3, "inspector": 4}
	for _, r := range Roles {
		i, ok := c.Baseline.Identities[r]
		if !ok || i.ID != strings.ToUpper(r)+"-001" || i.Role != strings.ToUpper(r) || i.Org != fmt.Sprintf("wx-org%d.chainmaker.org", orgs[r]) || !i.Enabled || i.Address == "" || seen[i.Address] {
			return c, fmt.Errorf("invalid frozen binding: %s", r)
		}
		seen[i.Address] = true
		p := filepath.Join(cfgDir, "sdk_config_3N_"+r+"_fix1.yml")
		f, e := os.Stat(p)
		if e != nil || !f.Mode().IsRegular() {
			return c, fmt.Errorf("missing SDK config for %s", r)
		}
		n := "CLIENT"
		if r == "admin" {
			n = "ADMIN"
		}
		c.Bindings[r] = Binding{i, n, p}
	}
	if len(c.Baseline.Identities) != 7 || len(c.Baseline.Orders) != 4 {
		return c, errors.New("unexpected baseline counts")
	}
	return c, nil
}

// EqualJSON：比较 JSON 字段及数值内容。
func EqualJSON(a, b []byte) bool {
	decode := func(raw []byte) ([]byte, error) {
		var v interface{}
		if !json.Valid(raw) {
			return nil, errors.New("invalid JSON")
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if e := d.Decode(&v); e != nil {
			return nil, e
		}
		return json.Marshal(v)
	}
	x, e := decode(a)
	y, f := decode(b)
	return e == nil && f == nil && bytes.Equal(x, y)
}
