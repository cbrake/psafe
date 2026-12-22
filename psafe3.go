package main

// A lossless reader and writer for the Password Safe V3 format
// (docs/formatV3.txt in the Password Safe source). Every header and record
// field is kept as the bytes read, in the order read, including field
// types psafe does not know; saving writes them back unchanged except for
// the fields psafe sets. That keeps databases written by newer versions of
// Password Safe intact.

import (
	"bytes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/twofish"
)

var (
	v3Tag = []byte("PWS3")
	v3EOF = []byte("PWS3-EOFPWS3-EOF")

	errWrongPassword = errors.New("wrong password")
)

const (
	blockSize = twofish.BlockSize // 16
	fieldEnd  = 0xff
	// minIter is the key-stretching minimum Password Safe enforces from
	// format 0x030F on; older files are raised to it when saved.
	minIter = 262144
)

// Header field types.
const (
	hdrLastSave     = 0x04
	hdrLastSaveWhat = 0x06
	hdrLastSaveUser = 0x07
	hdrLastSaveHost = 0x08
)

// Record field types.
const (
	fUUID            = 0x01
	fGroup           = 0x02
	fTitle           = 0x03
	fUsername        = 0x04
	fNotes           = 0x05
	fPassword        = 0x06
	fCreateTime      = 0x07
	fPasswordModTime = 0x08
	fModTime         = 0x0c
	fURL             = 0x0d
	fAutotype        = 0x0e
	fPasswordHistory = 0x0f
	fRunCommand      = 0x12
	fEmail           = 0x14
	fProtected       = 0x15
)

type field struct {
	typ  byte
	data []byte
}

// fields is a header or a record: its fields in file order, without the
// END field.
type fieldList []field

func (fs fieldList) get(t byte) []byte {
	for _, f := range fs {
		if f.typ == t {
			return f.data
		}
	}
	return nil
}

func (fs fieldList) has(t byte) bool {
	for _, f := range fs {
		if f.typ == t {
			return true
		}
	}
	return false
}

// set replaces the field of type t, keeping its place, or appends it. An
// empty value removes the field, as Password Safe does.
func (fs fieldList) set(t byte, v []byte) fieldList {
	out := fs[:0:0]
	done := false
	for _, f := range fs {
		if f.typ != t {
			out = append(out, f)
			continue
		}
		if !done && len(v) > 0 {
			out = append(out, field{t, append([]byte(nil), v...)})
		}
		done = true
	}
	if !done && len(v) > 0 {
		out = append(out, field{t, append([]byte(nil), v...)})
	}
	return out
}

func (fs fieldList) clone() fieldList {
	out := make(fieldList, len(fs))
	for i, f := range fs {
		out[i] = field{f.typ, append([]byte(nil), f.data...)}
	}
	return out
}

func timeField(t time.Time) []byte {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, uint32(t.Unix()))
	return b
}

func fieldTime(b []byte) time.Time {
	switch len(b) {
	case 4:
		return time.Unix(int64(binary.LittleEndian.Uint32(b)), 0)
	case 8:
		return time.Unix(int64(binary.LittleEndian.Uint64(b)), 0)
	}
	return time.Time{}
}

// v3File is a decrypted V3 database.
type v3File struct {
	salt      [32]byte
	iter      uint32
	stretched [32]byte // P', the key derived from the master password
	header    fieldList
	records   []fieldList
}

func stretchKey(password []byte, salt []byte, iter uint32) [32]byte {
	h := sha256.New()
	h.Write(password)
	h.Write(salt)
	var p [32]byte
	copy(p[:], h.Sum(nil))
	for i := uint32(0); i < iter; i++ {
		p = sha256.Sum256(p[:])
	}
	return p
}

// decodeV3 decrypts a V3 database with the master password.
func decodeV3(data []byte, password string) (*v3File, error) {
	const pre = 4 + 32 + 4 + 32 + 32 + 32 + 16
	if len(data) < pre+len(v3EOF)+32 || !bytes.Equal(data[:4], v3Tag) {
		return nil, errors.New("not a Password Safe V3 database")
	}
	f := &v3File{}
	copy(f.salt[:], data[4:36])
	f.iter = binary.LittleEndian.Uint32(data[36:40])
	f.stretched = stretchKey([]byte(password), f.salt[:], f.iter)
	hp := sha256.Sum256(f.stretched[:])
	if subtle.ConstantTimeCompare(hp[:], data[40:72]) != 1 {
		return nil, errWrongPassword
	}
	return f, f.decryptBody(data)
}

// decryptBody decrypts and checks everything after the key blocks, using
// the stretched key already in f.
func (f *v3File) decryptBody(data []byte) error {
	tf, err := twofish.NewCipher(f.stretched[:])
	if err != nil {
		return err
	}
	var k, l [32]byte
	for i := 0; i < 32; i += blockSize {
		tf.Decrypt(k[i:], data[72+i:])
		tf.Decrypt(l[i:], data[104+i:])
	}
	iv := data[136:152]
	end := len(data) - 32 - len(v3EOF)
	if end < 152 || !bytes.Equal(data[end:end+len(v3EOF)], v3EOF) || (end-152)%blockSize != 0 {
		return errors.New("damaged database: end marker not found")
	}
	kc, err := twofish.NewCipher(k[:])
	if err != nil {
		return err
	}
	plain := make([]byte, end-152)
	cipher.NewCBCDecrypter(kc, iv).CryptBlocks(plain, data[152:end])

	mac := hmac.New(sha256.New, l[:])
	pos := 0
	readFields := func() (fieldList, error) {
		var fs fieldList
		for {
			if pos+5 > len(plain) {
				return nil, errors.New("damaged database: record runs past the end")
			}
			n := int(binary.LittleEndian.Uint32(plain[pos:]))
			t := plain[pos+4]
			if n < 0 || pos+5+n > len(plain) {
				return nil, errors.New("damaged database: field runs past the end")
			}
			d := append([]byte(nil), plain[pos+5:pos+5+n]...)
			mac.Write(d)
			pos += 5 + n
			if r := pos % blockSize; r != 0 {
				pos += blockSize - r
			}
			if t == fieldEnd {
				return fs, nil
			}
			fs = append(fs, field{t, d})
		}
	}
	if f.header, err = readFields(); err != nil {
		return err
	}
	for pos < len(plain) {
		r, err := readFields()
		if err != nil {
			return err
		}
		f.records = append(f.records, r)
	}
	clear(plain)
	if !hmac.Equal(mac.Sum(nil), data[end+len(v3EOF):]) {
		return errors.New("damaged database: integrity check (HMAC) failed")
	}
	return nil
}

// encode encrypts the database with fresh keys K and L and a fresh IV, as
// Password Safe does on every save. The salt and stretched key are kept,
// except that key stretching below Password Safe's minimum is raised to
// it, which needs the master password.
func (f *v3File) encode(password string) ([]byte, error) {
	if f.iter < minIter && password != "" {
		if _, err := rand.Read(f.salt[:]); err != nil {
			return nil, err
		}
		f.iter = minIter
		f.stretched = stretchKey([]byte(password), f.salt[:], f.iter)
	}
	var k, l, iv [32]byte
	for _, b := range [][]byte{k[:], l[:], iv[:16]} {
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
	}
	var out bytes.Buffer
	out.Write(v3Tag)
	out.Write(f.salt[:])
	binary.Write(&out, binary.LittleEndian, f.iter)
	hp := sha256.Sum256(f.stretched[:])
	out.Write(hp[:])
	tf, err := twofish.NewCipher(f.stretched[:])
	if err != nil {
		return nil, err
	}
	blk := make([]byte, blockSize)
	for _, key := range [][]byte{k[:], l[:]} {
		for i := 0; i < 32; i += blockSize {
			tf.Encrypt(blk, key[i:])
			out.Write(blk)
		}
	}
	out.Write(iv[:16])

	var plain bytes.Buffer
	mac := hmac.New(sha256.New, l[:])
	writeFields := func(fs fieldList) error {
		for _, fd := range append(fs, field{typ: fieldEnd}) {
			binary.Write(&plain, binary.LittleEndian, uint32(len(fd.data)))
			plain.WriteByte(fd.typ)
			plain.Write(fd.data)
			mac.Write(fd.data)
			if r := (5 + len(fd.data)) % blockSize; r != 0 {
				pad := make([]byte, blockSize-r)
				if _, err := rand.Read(pad); err != nil {
					return err
				}
				plain.Write(pad)
			}
		}
		return nil
	}
	if err := writeFields(f.header); err != nil {
		return nil, err
	}
	for _, r := range f.records {
		if err := writeFields(r); err != nil {
			return nil, err
		}
	}
	kc, err := twofish.NewCipher(k[:])
	if err != nil {
		return nil, err
	}
	ct := make([]byte, plain.Len())
	cipher.NewCBCEncrypter(kc, iv[:16]).CryptBlocks(ct, plain.Bytes())
	clear(plain.Bytes())
	out.Write(ct)
	out.Write(v3EOF)
	out.Write(mac.Sum(nil))
	return out.Bytes(), nil
}

// sameContent reports whether two files hold the same header and records,
// field for field.
func sameContent(a, b *v3File) error {
	eq := func(x, y fieldList) bool {
		if len(x) != len(y) {
			return false
		}
		for i := range x {
			if x[i].typ != y[i].typ || !bytes.Equal(x[i].data, y[i].data) {
				return false
			}
		}
		return true
	}
	if !eq(a.header, b.header) {
		return errors.New("header differs")
	}
	if len(a.records) != len(b.records) {
		return fmt.Errorf("%d records instead of %d", len(b.records), len(a.records))
	}
	for i := range a.records {
		if !eq(a.records[i], b.records[i]) {
			return fmt.Errorf("record %d differs", i)
		}
	}
	return nil
}

func (f *v3File) clone() *v3File {
	c := *f
	c.header = f.header.clone()
	c.records = make([]fieldList, len(f.records))
	for i, r := range f.records {
		c.records[i] = r.clone()
	}
	return &c
}
