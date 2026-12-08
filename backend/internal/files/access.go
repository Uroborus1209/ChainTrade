package files

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
)

var ErrMissing = errors.New("file content missing")
var hashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type Integrity struct {
	Status       string `json:"status"`
	Scope        string `json:"scope"`
	ExpectedHash string `json:"expected_hash"`
	ActualHash   string `json:"actual_hash,omitempty"`
}

func validMetadata(u Upload) bool {
	p, ok := prefixes[u.Category]
	return ok && hashPattern.MatchString(u.Hash) && u.URI == p+"/"+u.Hash+".pdf" && ValidName(u.Name) && u.Size > 0 && u.Size <= MaxSize
}

// verifiedBytes：处理文件访问权限与完整性校验
func (s *Store) verifiedBytes(ctx context.Context, u Upload) ([]byte, Integrity, error) {
	v := Integrity{Status: "UNAVAILABLE", Scope: "LOCAL_UPLOAD", ExpectedHash: u.Hash}
	if err := ctx.Err(); err != nil {
		return nil, v, err
	}
	if !validMetadata(u) {
		return nil, v, ErrIntegrity
	}
	p := filepath.Join(s.root, prefixes[u.Category])
	path := filepath.Join(p, u.Hash+".pdf")
	for _, d := range []string{s.root, p} {
		if err := secure(d, true); err != nil {
			return nil, v, ErrIntegrity
		}
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if errors.Is(err, syscall.ENOENT) {
		v.Status = "MISSING"
		return nil, v, ErrMissing
	}
	if errors.Is(err, syscall.ELOOP) {
		v.Status = "MISMATCH"
		return nil, v, ErrIntegrity
	}
	if err != nil {
		return nil, v, err
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, v, err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok || !st.Mode().IsRegular() || sys.Uid != uint32(os.Geteuid()) || st.Mode().Perm()&0077 != 0 || sys.Nlink != 1 || st.Size() > MaxSize {
		v.Status = "MISMATCH"
		return nil, v, ErrIntegrity
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxSize+1))
	if err != nil {
		return nil, v, err
	}
	if err = ctx.Err(); err != nil {
		return nil, v, err
	}
	sum := sha256.Sum256(data)
	v.ActualHash = hex.EncodeToString(sum[:])
	if int64(len(data)) != u.Size || v.ActualHash != u.Hash {
		v.Status = "MISMATCH"
		return nil, v, ErrIntegrity
	}
	v.Status = "MATCH"
	return data, v, nil
}
func (s *Store) takeRead(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case s.readSlots <- struct{}{}:
		return nil
	default:
		return ErrBusy
	}
}

// 校验文件归属后提供文件内容
func (s *Store) WithOwnedContent(ctx context.Context, owner int64, uid string, consume func(Upload, []byte) error) error {
	u, err := s.Get(ctx, owner, uid)
	if err != nil {
		return err
	}
	if consume == nil {
		return ErrInvalid
	}
	if err = s.takeRead(ctx); err != nil {
		return err
	}
	defer func() { <-s.readSlots }()
	b, _, err := s.verifiedBytes(ctx, u)
	if err != nil {
		return err
	}
	return consume(u, b)
}
func (s *Store) InspectOwned(ctx context.Context, owner int64, uid string) (Integrity, error) {
	u, err := s.Get(ctx, owner, uid)
	if err != nil {
		return Integrity{}, err
	}
	if err = s.takeRead(ctx); err != nil {
		return Integrity{}, err
	}
	defer func() { <-s.readSlots }()
	_, v, err := s.verifiedBytes(ctx, u)
	if v.Status == "MISSING" || v.Status == "MISMATCH" {
		return v, nil
	}
	return v, err
}

// 解析待提交的上传文件
func (s *Store) ResolveUpload(ctx context.Context, owner int64, uid, category string) (Upload, error) {
	var result Upload
	if _, ok := prefixes[category]; !ok {
		return result, ErrInvalid
	}
	err := s.WithOwnedContent(ctx, owner, uid, func(u Upload, _ []byte) error {
		if u.Category != category {
			return ErrInvalid
		}
		result = u
		return nil
	})
	return result, err
}
