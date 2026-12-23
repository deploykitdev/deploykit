package sqlite

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.FileStorage = (*FileStorage)(nil)

// FileStorage keeps files in the database, for small ones such as avatars.
// Files then travel with the database: one file to back up, and Litestream
// replicates them with everything else. The cost is that every Put holds
// the single writer while its file is written, and every byte grows the
// database and its WAL, hence MaxSize.
//
// Each Put and Open holds its whole file in memory.
type FileStorage struct {
	db        *DB
	store     string
	urlPrefix string
	signer    *deploykit.FileURLSigner

	// MaxSize is the largest file Put accepts, in bytes.
	// Defaults to 10 MiB.
	MaxSize int64
}

// NewPublicFileStorage returns a store whose files anyone with the URL
// can fetch, for as long as they exist. URLs are urlPrefix, then "/" and
// the key: the path the transport serves the store's files under.
func NewPublicFileStorage(db *DB, urlPrefix string) *FileStorage {
	return &FileStorage{db: db, store: "public", urlPrefix: urlPrefix, MaxSize: 10 << 20}
}

// NewPrivateFileStorage returns a store whose URLs are signed by signer
// and work only for the ttl given to URL. URLs are built as in a public
// store, then signed; the transport that serves them verifies them with
// the same signer. It panics without a signer, so the mistake shows at
// startup rather than at the first link.
func NewPrivateFileStorage(db *DB, urlPrefix string, signer *deploykit.FileURLSigner) *FileStorage {
	if signer == nil {
		panic("sqlite: private file storage needs a signer")
	}
	return &FileStorage{db: db, store: "private", urlPrefix: urlPrefix, signer: signer, MaxSize: 10 << 20}
}

// The file is read in full before the write
// transaction begins, so a slow reader, such as an upload, never holds
// the writer.
func (s *FileStorage) Put(ctx context.Context, key string, r io.Reader, info deploykit.FileInfo) error {
	if err := deploykit.ValidateFileKey(key); err != nil {
		return err
	}
	if err := info.Validate(); err != nil {
		return err
	}
	if info.Size > s.MaxSize {
		return deploykit.Errorf(deploykit.EINVALID, "File too large.")
	}
	if info.ContentType == "" {
		info.ContentType = "application/octet-stream"
	}
	data, err := readExactly(r, info.Size)
	if err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := putFile(ctx, tx, s.store, key, info.ContentType, data); err != nil {
		return err
	}
	return tx.Commit()
}

// Open returns a file, read in full, so the read is over before the caller
// reads, however slowly.
//
// Unlike other reads, it begins no transaction: its one SELECT is a read
// transaction of its own in SQLite, and database/sql's BEGIN and ROLLBACK
// would cost more than reading a small file (BenchmarkFileStorage_Open).
func (s *FileStorage) Open(ctx context.Context, key string) (io.ReadCloser, deploykit.FileInfo, error) {
	if err := deploykit.ValidateFileKey(key); err != nil {
		return nil, deploykit.FileInfo{}, err
	}

	contentType, data, err := findFile(ctx, s.db.read, s.store, key)
	if err != nil {
		return nil, deploykit.FileInfo{}, err
	}
	info := deploykit.FileInfo{ContentType: contentType, Size: int64(len(data))}
	return io.NopCloser(bytes.NewReader(data)), info, nil
}

func (s *FileStorage) Delete(ctx context.Context, key string) error {
	if err := deploykit.ValidateFileKey(key); err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := deleteFile(ctx, tx, s.store, key); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *FileStorage) URL(ctx context.Context, key string, ttl time.Duration) (string, error) {
	if err := deploykit.ValidateFileKey(key); err != nil {
		return "", err
	}
	path := s.urlPrefix + "/" + key
	if s.store == "public" {
		return path, nil
	}
	return s.signer.Sign(path, ttl)
}

func putFile(ctx context.Context, tx *Tx, store, key, contentType string, data []byte) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO files (store, key, content_type, created_at, data)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (store, key) DO UPDATE SET
			content_type = excluded.content_type,
			created_at = excluded.created_at,
			data = excluded.data
	`, store, key, contentType, (*NullTime)(&tx.now), data)
	if err != nil {
		return fmt.Errorf("upsert file: %w", err)
	}
	return nil
}

func findFile(ctx context.Context, read *sql.DB, store, key string) (contentType string, data []byte, err error) {
	err = read.QueryRowContext(ctx, `
		SELECT content_type, data
		FROM files
		WHERE store = ? AND key = ?
	`, store, key).Scan(&contentType, (*blob)(&data))
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, deploykit.Errorf(deploykit.ENOTFOUND, "File not found.")
	}
	if err != nil {
		return "", nil, fmt.Errorf("select file: %w", err)
	}
	return contentType, data, nil
}

func deleteFile(ctx context.Context, tx *Tx, store, key string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM files WHERE store = ? AND key = ?`, store, key); err != nil {
		return fmt.Errorf("delete file: %w", err)
	}
	return nil
}

// Returns EINVALID if r ends
// sooner or holds more.
func readExactly(r io.Reader, size int64) ([]byte, error) {
	data := make([]byte, size)
	if _, err := io.ReadFull(r, data); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
			return nil, deploykit.Errorf(deploykit.EINVALID, "File shorter than its size.")
		}
		return nil, fmt.Errorf("read file: %w", err)
	}
	var extra [1]byte
	switch _, err := io.ReadFull(r, extra[:]); {
	case err == nil:
		return nil, deploykit.Errorf(deploykit.EINVALID, "File longer than its size.")
	case !errors.Is(err, io.EOF):
		return nil, fmt.Errorf("read file: %w", err)
	}
	return data, nil
}

// blob scans a BLOB without the copy database/sql makes for a []byte
// destination. That copy guards against a driver reusing its buffer for
// the next row, but modernc.org/sqlite allocates a new slice for every
// BLOB it returns, so keeping it is safe, and halves what Open allocates.
type blob []byte

func (b *blob) Scan(src any) error {
	v, ok := src.([]byte)
	if !ok {
		return fmt.Errorf("scan blob: got %T", src)
	}
	*b = v
	return nil
}
