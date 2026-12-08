CREATE TABLE operations (
 operation_id TEXT PRIMARY KEY NOT NULL CHECK(length(operation_id)=32 AND operation_id NOT GLOB '*[^0-9a-f]*'),
 account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
 identity_id TEXT NOT NULL REFERENCES accounts(identity_id) ON DELETE RESTRICT,
 method TEXT NOT NULL CHECK(length(method) BETWEEN 1 AND 64),
 business_id TEXT NOT NULL CHECK(length(business_id) BETWEEN 1 AND 64),
 request_id TEXT NOT NULL CHECK(length(request_id) BETWEEN 1 AND 64),
 payload BLOB NOT NULL CHECK(typeof(payload)='blob' AND length(payload) BETWEEN 2 AND 65536),
 payload_hash TEXT NOT NULL CHECK(length(payload_hash)=64 AND payload_hash NOT GLOB '*[^0-9a-f]*'),
 status TEXT NOT NULL CHECK(status IN ('PREPARED','SUBMITTING','CONFIRMED','REJECTED','UNKNOWN','RECONCILED')),
 outcome TEXT NOT NULL DEFAULT '' CHECK(outcome IN ('','SUCCESS','REJECTED')),
 result BLOB,
 error_code TEXT NOT NULL DEFAULT '',
 created_at INTEGER NOT NULL,
 updated_at INTEGER NOT NULL CHECK(updated_at>=created_at),
 UNIQUE(identity_id,request_id),
 CHECK((status IN ('PREPARED','SUBMITTING','UNKNOWN') AND outcome='' AND result IS NULL) OR
 (status='CONFIRMED' AND outcome='SUCCESS' AND result IS NOT NULL) OR
 (status='REJECTED' AND outcome='REJECTED' AND result IS NULL) OR
 (status='RECONCILED' AND ((outcome='SUCCESS' AND result IS NOT NULL) OR (outcome='REJECTED' AND result IS NULL))))
);
CREATE INDEX operations_owner ON operations(account_id,operation_id);
CREATE TRIGGER operation_identity_match BEFORE INSERT ON operations
WHEN NOT EXISTS(SELECT 1 FROM accounts WHERE id=NEW.account_id AND identity_id=NEW.identity_id AND enabled=1)
BEGIN SELECT RAISE(ABORT,'operation account binding'); END;
CREATE TRIGGER operation_immutable BEFORE UPDATE OF operation_id,account_id,identity_id,method,business_id,request_id,payload,payload_hash,created_at ON operations
BEGIN SELECT RAISE(ABORT,'immutable operation request'); END;
CREATE TRIGGER operation_transition BEFORE UPDATE OF status ON operations
WHEN NOT ((OLD.status='PREPARED' AND NEW.status='SUBMITTING') OR
 (OLD.status='SUBMITTING' AND NEW.status IN ('CONFIRMED','REJECTED','UNKNOWN','RECONCILED')) OR
 (OLD.status='UNKNOWN' AND NEW.status IN ('UNKNOWN','RECONCILED')))
BEGIN SELECT RAISE(ABORT,'invalid operation transition'); END;
CREATE TABLE operation_attempts (
 tx_id TEXT PRIMARY KEY NOT NULL CHECK(length(tx_id)=64 AND tx_id NOT GLOB '*[^0-9a-f]*'),
 operation_id TEXT NOT NULL REFERENCES operations(operation_id) ON DELETE RESTRICT,
 attempt_no INTEGER NOT NULL CHECK(attempt_no>0),
 submitted_at INTEGER NOT NULL,
 checked_at INTEGER CHECK(checked_at IS NULL OR checked_at>=submitted_at),
 status TEXT NOT NULL CHECK(status IN ('SUBMITTING','UNKNOWN','SUCCESS','REJECTED')),
 error_code TEXT NOT NULL DEFAULT '',
 UNIQUE(operation_id,attempt_no)
);
CREATE TRIGGER attempt_immutable BEFORE UPDATE OF tx_id,operation_id,attempt_no,submitted_at ON operation_attempts
BEGIN SELECT RAISE(ABORT,'immutable attempt'); END;
CREATE TRIGGER attempt_transition BEFORE UPDATE OF status ON operation_attempts
WHEN OLD.status NOT IN ('SUBMITTING','UNKNOWN') OR NEW.status NOT IN ('UNKNOWN','SUCCESS','REJECTED')
BEGIN SELECT RAISE(ABORT,'invalid attempt transition'); END;
