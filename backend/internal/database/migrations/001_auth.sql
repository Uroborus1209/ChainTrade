CREATE TABLE accounts (
  id INTEGER PRIMARY KEY,
  username TEXT NOT NULL UNIQUE CHECK(username IN ('admin','exporter','importer','carrier','bank','customs','inspector')),
  role TEXT NOT NULL UNIQUE CHECK(role = upper(username)),
  identity_id TEXT NOT NULL UNIQUE CHECK(identity_id = role || '-001'),
  address TEXT NOT NULL UNIQUE CHECK(length(address)>0),
  org_id TEXT NOT NULL CHECK(length(org_id)>0),
  native_role TEXT NOT NULL CHECK(native_role = CASE WHEN username='admin' THEN 'ADMIN' ELSE 'CLIENT' END),
  password_hash TEXT NOT NULL CHECK(length(password_hash)>0),
  enabled INTEGER NOT NULL DEFAULT 1 CHECK(enabled IN (0,1)),
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL CHECK(updated_at>=created_at)
);
CREATE TRIGGER accounts_binding_immutable BEFORE UPDATE OF username,role,identity_id,address,org_id,native_role ON accounts
BEGIN SELECT RAISE(ABORT,'immutable identity binding'); END;
CREATE TABLE sessions (
  token_hash BLOB PRIMARY KEY NOT NULL CHECK(typeof(token_hash)='blob' AND length(token_hash)=32),
  account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
  csrf_hash BLOB NOT NULL CHECK(typeof(csrf_hash)='blob' AND length(csrf_hash)=32),
  created_at INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL CHECK(last_seen_at>=created_at),
  idle_expires_at INTEGER NOT NULL CHECK(idle_expires_at>=last_seen_at),
  absolute_expires_at INTEGER NOT NULL CHECK(absolute_expires_at>=idle_expires_at),
  revoked_at INTEGER CHECK(revoked_at IS NULL OR revoked_at>=created_at)
);
CREATE INDEX sessions_account ON sessions(account_id,revoked_at);
CREATE TABLE auth_events (
  id INTEGER PRIMARY KEY,
  account_id INTEGER REFERENCES accounts(id) ON DELETE RESTRICT,
  event_type TEXT NOT NULL CHECK(event_type IN ('ACCOUNT_INIT','PASSWORD_CHANGE','PASSWORD_RESET','ACCOUNT_DISABLE','ACCOUNT_ENABLE','LOGIN_SUCCESS','LOGIN_FAILURE','LOGOUT','SESSION_REVOKE')),
  occurred_at INTEGER NOT NULL
);
CREATE INDEX auth_events_account ON auth_events(account_id,occurred_at);
