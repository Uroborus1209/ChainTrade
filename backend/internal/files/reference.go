package files

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 标识具体业务版本的文件关联信息
type BusinessKey struct {
	Type, ID string
	Version  int64
}
type BusinessFile struct {
	Key                       BusinessKey
	Category, Name, Hash, URI string
}
type BusinessLookup func(context.Context, int64, BusinessKey) (BusinessFile, error)
type ConfirmedFile struct {
	File        BusinessFile
	TxID        string
	ConfirmedAt int64
}
type ConfirmationLookup func(context.Context, int64, BusinessKey, string) (ConfirmedFile, error)

func validKey(k BusinessKey) bool {
	if k.Version < 0 {
		return false
	}
	for _, v := range []string{k.Type, k.ID} {
		if v == "" || len(v) > 128 || strings.TrimSpace(v) != v || !utf8.ValidString(v) {
			return false
		}
		for _, r := range v {
			if unicode.IsControl(r) {
				return false
			}
		}
	}
	return true
}
func validBusiness(m BusinessFile, k BusinessKey) bool {
	p, ok := prefixes[m.Category]
	return validKey(k) && m.Key == k && ok && ValidName(m.Name) && hashPattern.MatchString(m.Hash) && m.URI == p+"/"+m.Hash+".pdf"
}
func (s *Store) businessObject(ctx context.Context, m BusinessFile) (int64, Upload, error) {
	u := Upload{Category: m.Category, Name: m.Name, Hash: m.Hash, URI: m.URI}
	var obj int64
	var uri string
	e := s.db.QueryRowContext(ctx, `SELECT id,uri,size_bytes FROM file_objects WHERE category=? AND sha256=?`, m.Category, m.Hash).Scan(&obj, &uri, &u.Size)
	if errors.Is(e, sql.ErrNoRows) {
		return 0, u, ErrMissing
	}
	if e != nil {
		return 0, u, e
	}
	if uri != m.URI || !validMetadata(u) {
		return 0, u, ErrIntegrity
	}
	return obj, u, nil
}

// 校验业务文件的归属及完整性
func (s *Store) InspectBusiness(ctx context.Context, owner int64, k BusinessKey, lookup BusinessLookup) (Integrity, error) {
	if owner <= 0 || !validKey(k) || lookup == nil {
		return Integrity{}, ErrInvalid
	}
	m, e := lookup(ctx, owner, k)
	if e != nil {
		return Integrity{}, e
	}
	if !validBusiness(m, k) {
		return Integrity{}, ErrIntegrity
	}
	_, u, e := s.businessObject(ctx, m)
	if errors.Is(e, ErrMissing) {
		return Integrity{Status: "MISSING", Scope: "CHAIN_METADATA", ExpectedHash: m.Hash}, nil
	}
	if e != nil {
		return Integrity{}, e
	}
	if e = s.takeRead(ctx); e != nil {
		return Integrity{}, e
	}
	defer func() { <-s.readSlots }()
	_, v, e := s.verifiedBytes(ctx, u)
	v.Scope = "CHAIN_METADATA"
	if v.Status == "MISSING" || v.Status == "MISMATCH" {
		return v, nil
	}
	return v, e
}

// 校验业务权限后读取指定版本文件
func (s *Store) WithBusinessContent(ctx context.Context, owner int64, k BusinessKey, lookup BusinessLookup, consume func(BusinessFile, []byte) error) error {
	if owner <= 0 || !validKey(k) || lookup == nil || consume == nil {
		return ErrInvalid
	}
	m, e := lookup(ctx, owner, k)
	if e != nil {
		return e
	}
	if !validBusiness(m, k) {
		return ErrIntegrity
	}
	_, u, e := s.businessObject(ctx, m)
	if e != nil {
		return e
	}
	if e = s.takeRead(ctx); e != nil {
		return e
	}
	defer func() { <-s.readSlots }()
	b, _, e := s.verifiedBytes(ctx, u)
	if e != nil {
		return e
	}
	return consume(m, b)
}

// 记录已确认的业务文件关联
func (s *Store) RecordConfirmedReference(ctx context.Context, owner int64, k BusinessKey, txID, uploadID string, lookup ConfirmationLookup) error {
	if owner <= 0 || !validKey(k) || !hashPattern.MatchString(txID) || lookup == nil {
		return ErrInvalid
	}
	m, e := lookup(ctx, owner, k, txID)
	if e != nil {
		return e
	}
	if m.TxID != txID || m.ConfirmedAt <= 0 || !validBusiness(m.File, k) {
		return ErrIntegrity
	}
	u, e := s.ResolveUpload(ctx, owner, uploadID, m.File.Category)
	if e != nil {
		return e
	}
	if u.Hash != m.File.Hash || u.URI != m.File.URI || u.Name != m.File.Name {
		return ErrIntegrity
	}
	obj, _, e := s.businessObject(ctx, m.File)
	if e != nil {
		return e
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, e = tx.ExecContext(ctx, `INSERT INTO file_references(file_object_id,business_type,business_id,business_version,tx_id,confirmed_at) VALUES(?,?,?,?,?,?) ON CONFLICT(file_object_id,business_type,business_id,business_version,tx_id) DO NOTHING`, obj, k.Type, k.ID, k.Version, txID, m.ConfirmedAt)
	if e != nil {
		return e
	}
	var at int64
	if e = tx.QueryRowContext(ctx, `SELECT confirmed_at FROM file_references WHERE file_object_id=? AND business_type=? AND business_id=? AND business_version=? AND tx_id=?`, obj, k.Type, k.ID, k.Version, txID).Scan(&at); e != nil {
		return e
	}
	if at != m.ConfirmedAt {
		return ErrIntegrity
	}
	return tx.Commit()
}
