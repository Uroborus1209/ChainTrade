CREATE TABLE file_objects (
 id INTEGER PRIMARY KEY,
 category TEXT NOT NULL CHECK(category IN ('CONTRACT','LETTER_OF_CREDIT','BILL_OF_LADING','SHIPMENT_EVIDENCE','INSPECTION_REPORT','CERTIFICATE_OF_ORIGIN','CUSTOMS_DECLARATION','COMMERCIAL_INVOICE','DELIVERY_RECEIPT')),
 sha256 TEXT NOT NULL CHECK(length(sha256)=64 AND sha256 NOT GLOB '*[^0-9a-f]*'),
 uri TEXT NOT NULL UNIQUE,
 size_bytes INTEGER NOT NULL CHECK(size_bytes BETWEEN 1 AND 20971520),
 created_at INTEGER NOT NULL,
 UNIQUE(category,sha256)
);
CREATE TABLE file_uploads (
 upload_id TEXT PRIMARY KEY NOT NULL CHECK(length(upload_id)=32 AND upload_id NOT GLOB '*[^0-9a-f]*'),
 file_object_id INTEGER NOT NULL REFERENCES file_objects(id) ON DELETE RESTRICT,
 account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
 original_name TEXT NOT NULL CHECK(length(original_name) BETWEEN 1 AND 256),
 created_at INTEGER NOT NULL
);
CREATE INDEX file_uploads_owner ON file_uploads(account_id,upload_id);
CREATE TABLE file_references (
 id INTEGER PRIMARY KEY,
 file_object_id INTEGER NOT NULL REFERENCES file_objects(id) ON DELETE RESTRICT,
 business_type TEXT NOT NULL CHECK(length(business_type)>0),
 business_id TEXT NOT NULL CHECK(length(business_id)>0),
 business_version INTEGER NOT NULL CHECK(business_version>=0),
 tx_id TEXT NOT NULL CHECK(length(tx_id)>0),
 confirmed_at INTEGER NOT NULL,
 UNIQUE(file_object_id,business_type,business_id,business_version,tx_id)
);
