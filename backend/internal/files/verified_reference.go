package files

import (
	"context"
)

// 记录经核验的业务文件关联
func (s *Store) RecordVerifiedBusinessReference(ctx context.Context, owner int64, k BusinessKey, txID string, lookup ConfirmationLookup) error {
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
	obj, u, e := s.businessObject(ctx, m.File)
	if e != nil {
		return e
	}
	if e = s.takeRead(ctx); e != nil {
		return e
	}
	defer func() { <-s.readSlots }()
	if _, _, e = s.verifiedBytes(ctx, u); e != nil {
		return e
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var count int
	if e = tx.QueryRowContext(ctx, `SELECT count(*) FROM file_references WHERE business_type=? AND business_id=? AND business_version=? AND tx_id=? AND file_object_id<>?`, k.Type, k.ID, k.Version, txID, obj).Scan(&count); e != nil {
		return e
	}
	if count != 0 {
		return ErrIntegrity
	}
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
