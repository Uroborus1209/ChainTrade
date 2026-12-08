// files 包负责不可变 PDF 文件存储及归属记录管理。
package files

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

const MaxSize int64 = 20 << 20
const reserve uint64 = 1 << 30

var (
	ErrInvalid   = errors.New("invalid file input")
	ErrTooLarge  = errors.New("file too large")
	ErrBusy      = errors.New("upload capacity unavailable")
	ErrIntegrity = errors.New("file integrity mismatch")
	ErrNotFound  = errors.New("upload not found")
)
var prefixes = map[string]string{
	"CONTRACT": "contracts", "LETTER_OF_CREDIT": "letters_of_credit", "BILL_OF_LADING": "bills_of_lading", "SHIPMENT_EVIDENCE": "shipment_evidence", "INSPECTION_REPORT": "inspection_reports", "CERTIFICATE_OF_ORIGIN": "certificates_of_origin", "CUSTOMS_DECLARATION": "customs_declarations", "COMMERCIAL_INVOICE": "commercial_invoices", "DELIVERY_RECEIPT": "delivery_receipts",
}
var uploadID = regexp.MustCompile(`^[0-9a-f]{32}$`)
var pdfHeader = regexp.MustCompile(`^%PDF-(1\.[0-9]|2\.0)[\r\n]`)

type Upload struct {
	ID       string `json:"upload_id"`
	Category string `json:"category"`
	Name     string `json:"file_name"`
	Hash     string `json:"file_hash"`
	URI      string `json:"file_uri"`
	Size     int64  `json:"size_bytes"`
	Created  int64  `json:"created_at"`
}
type Page struct {
	Items      []Upload `json:"items"`
	HasMore    bool     `json:"has_more"`
	NextCursor string   `json:"next_cursor"`
}
type Store struct {
	db        *sql.DB
	root      string
	slots     chan struct{}
	readSlots chan struct{}
}

func secure(path string, dir bool) error {
	st, e := os.Lstat(path)
	if e != nil {
		return e
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok || sys.Uid != uint32(os.Geteuid()) || st.Mode().Perm()&0077 != 0 || (dir && !st.IsDir()) || (!dir && (!st.Mode().IsRegular() || sys.Nlink != 1)) {
		return ErrIntegrity
	}
	return nil
}
func syncDir(path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
func Open(db *sql.DB, dataRoot string) (*Store, error) {
	if db == nil || !filepath.IsAbs(dataRoot) || filepath.Clean(dataRoot) != dataRoot {
		return nil, ErrInvalid
	}
	if e := secure(dataRoot, true); e != nil {
		return nil, e
	}
	root := filepath.Join(dataRoot, "files")
	dirs := []string{root, filepath.Join(root, ".tmp"), filepath.Join(root, ".recovery")}
	for _, p := range prefixes {
		dirs = append(dirs, filepath.Join(root, p))
	}
	for _, p := range dirs {
		if e := os.Mkdir(p, 0700); e != nil && !os.IsExist(e) {
			return nil, e
		}
		if e := secure(p, true); e != nil {
			return nil, e
		}
	}
	if e := syncDir(root); e != nil {
		return nil, e
	}
	if e := syncDir(dataRoot); e != nil {
		return nil, e
	}
	return &Store{db: db, root: root, slots: make(chan struct{}, 2), readSlots: make(chan struct{}, 2)}, nil
}
func ValidName(name string) bool {
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 256 || strings.TrimSpace(name) != name || !strings.HasSuffix(strings.ToLower(name), ".pdf") || strings.ContainsAny(name, "/\\") {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func ValidID(id string) bool { return uploadID.MatchString(id) }
func (s *Store) acquire() error {
	select {
	case s.slots <- struct{}{}:
	default:
		return ErrBusy
	}
	var v syscall.Statfs_t
	if e := syscall.Statfs(s.root, &v); e != nil || uint64(v.Bavail)*uint64(v.Bsize) < reserve+uint64(2*MaxSize) {
		<-s.slots
		return ErrBusy
	}
	return nil
}
func id() (string, error) {
	b := make([]byte, 16)
	_, e := rand.Read(b)
	return hex.EncodeToString(b), e
}
func pdfOK(f *os.File, n int64) bool {
	if n < 16 {
		return false
	}
	head := make([]byte, 9)
	if _, e := f.ReadAt(head, 0); e != nil || !pdfHeader.Match(head) {
		return false
	}
	k := n
	if k > 4096 {
		k = 4096
	}
	tail := make([]byte, int(k))
	if _, e := f.ReadAt(tail, n-k); e != nil {
		return false
	}
	return strings.HasSuffix(strings.TrimRight(string(tail), "\x00\t\n\f\r "), "%%EOF")
}
func validateExisting(path, hash string, size int64) error {
	if e := secure(path, false); e != nil {
		return ErrIntegrity
	}
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || st.Size() != size {
		return ErrIntegrity
	}
	h := sha256.New()
	n, e := io.Copy(h, io.LimitReader(f, size+1))
	if e != nil || n != size || hex.EncodeToString(h.Sum(nil)) != hash {
		return ErrIntegrity
	}
	return nil
}

// 保存上传文件并登记元数据
func (s *Store) Save(ctx context.Context, owner int64, category, name string, r io.Reader, finish func() error) (Upload, error) {
	var u Upload
	prefix, ok := prefixes[category]
	if !ok || !ValidName(name) || owner <= 0 || r == nil {
		return u, ErrInvalid
	}
	if e := s.acquire(); e != nil {
		return u, e
	}
	defer func() { <-s.slots }()
	for _, p := range []string{s.root, filepath.Join(s.root, ".tmp"), filepath.Join(s.root, ".recovery"), filepath.Join(s.root, prefix)} {
		if e := secure(p, true); e != nil {
			return u, e
		}
	}
	f, e := os.CreateTemp(filepath.Join(s.root, ".tmp"), "upload-")
	if e != nil {
		return u, e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	defer f.Close()
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, MaxSize+1))
	if e != nil {
		return u, e
	}
	if n > MaxSize {
		return u, ErrTooLarge
	}
	if !pdfOK(f, n) {
		return u, ErrInvalid
	}
	if finish != nil {
		if e = finish(); e != nil {
			return u, e
		}
	}
	if e = ctx.Err(); e != nil {
		return u, e
	}
	if e = f.Sync(); e != nil {
		return u, e
	}
	if e = f.Close(); e != nil {
		return u, e
	}
	uid, e := id()
	if e != nil {
		return u, e
	}
	hash := hex.EncodeToString(h.Sum(nil))
	u = Upload{ID: uid, Category: category, Name: name, Hash: hash, URI: prefix + "/" + hash + ".pdf", Size: n, Created: time.Now().Unix()}
	journal := filepath.Join(s.root, ".recovery", uid+".json")
	j, e := os.OpenFile(journal, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return Upload{}, e
	}
	e = json.NewEncoder(j).Encode(struct {
		Owner  int64  `json:"account_id"`
		Upload Upload `json:"upload"`
	}{owner, u})
	if e == nil {
		e = j.Sync()
	}
	ce := j.Close()
	if e != nil {
		return Upload{}, e
	}
	if ce != nil {
		return Upload{}, ce
	}
	if e = syncDir(filepath.Dir(journal)); e != nil {
		return Upload{}, e
	}
	dest := filepath.Join(s.root, filepath.FromSlash(u.URI))
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return Upload{}, e
	}
	defer tx.Rollback()
	var role string
	var enabled bool
	if e = tx.QueryRowContext(ctx, "SELECT role,enabled FROM accounts WHERE id=?", owner).Scan(&role, &enabled); e != nil || !enabled || role == "ADMIN" {
		return Upload{}, ErrNotFound
	}
	var oldURI string
	var oldSize int64
	e = tx.QueryRowContext(ctx, `SELECT uri,size_bytes FROM file_objects WHERE category=? AND sha256=?`, category, hash).Scan(&oldURI, &oldSize)
	if e == nil {
		if oldURI != u.URI || oldSize != n {
			return Upload{}, ErrIntegrity
		}
		if e = validateExisting(dest, hash, n); e != nil {
			return Upload{}, e
		}
	} else if !errors.Is(e, sql.ErrNoRows) {
		return Upload{}, e
	}
	if e = os.Link(tmp, dest); e != nil {
		if !os.IsExist(e) {
			return Upload{}, e
		}
		if e = validateExisting(dest, hash, n); e != nil {
			return Upload{}, e
		}
	} else {
		if e = os.Remove(tmp); e != nil {
			return Upload{}, e
		}
	}
	if e = syncDir(filepath.Dir(dest)); e != nil {
		return Upload{}, e
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO file_objects(category,sha256,uri,size_bytes,created_at) VALUES(?,?,?,?,?) ON CONFLICT(category,sha256) DO NOTHING`, category, hash, u.URI, n, u.Created); e != nil {
		return Upload{}, e
	}
	var obj, size int64
	var uri string
	if e = tx.QueryRowContext(ctx, `SELECT id,uri,size_bytes FROM file_objects WHERE category=? AND sha256=?`, category, hash).Scan(&obj, &uri, &size); e != nil {
		return Upload{}, e
	}
	if uri != u.URI || size != n {
		return Upload{}, ErrIntegrity
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO file_uploads(upload_id,file_object_id,account_id,original_name,created_at) VALUES(?,?,?,?,?)`, uid, obj, owner, name, u.Created); e != nil {
		return Upload{}, e
	}
	if e = tx.Commit(); e != nil {
		return Upload{}, e
	}
	if e = os.Remove(journal); e == nil {
		_ = syncDir(filepath.Dir(journal))
	}
	return u, nil
}

const selectUpload = `SELECT u.upload_id,o.category,u.original_name,o.sha256,o.uri,o.size_bytes,u.created_at FROM file_uploads u JOIN file_objects o ON o.id=u.file_object_id `

func scan(r interface{ Scan(...any) error }) (Upload, error) {
	var u Upload
	e := r.Scan(&u.ID, &u.Category, &u.Name, &u.Hash, &u.URI, &u.Size, &u.Created)
	return u, e
}
func (s *Store) Get(ctx context.Context, owner int64, uid string) (Upload, error) {
	if !ValidID(uid) {
		return Upload{}, ErrInvalid
	}
	u, e := scan(s.db.QueryRowContext(ctx, selectUpload+`WHERE u.account_id=? AND u.upload_id=?`, owner, uid))
	if errors.Is(e, sql.ErrNoRows) {
		return Upload{}, ErrNotFound
	}
	return u, e
}
func (s *Store) List(ctx context.Context, owner int64, cursor string, size int) (Page, error) {
	p := Page{Items: []Upload{}}
	if size < 1 || size > 100 || (cursor != "" && !ValidID(cursor)) {
		return p, ErrInvalid
	}
	rows, e := s.db.QueryContext(ctx, selectUpload+`WHERE u.account_id=? AND u.upload_id>? ORDER BY u.upload_id LIMIT ?`, owner, cursor, size+1)
	if e != nil {
		return p, e
	}
	defer rows.Close()
	for rows.Next() {
		u, e := scan(rows)
		if e != nil {
			return p, e
		}
		if len(p.Items) == size {
			p.HasMore = true
			p.NextCursor = p.Items[size-1].ID
			break
		}
		p.Items = append(p.Items, u)
	}
	return p, rows.Err()
}
