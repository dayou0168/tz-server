package authpassword

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	MinLength = 8
	timeCost  = uint32(2)
	memoryKiB = uint32(64 * 1024)
	threads   = uint8(2)
	saltLen   = 16
	keyLen    = uint32(32)
)

var ErrTooShort = errors.New("password too short")

func Validate(password string) error {
	if utf8.RuneCountInString(password) < MinLength {
		return ErrTooShort
	}
	return nil
}

func Hash(password string) (string, error) {
	if err := Validate(password); err != nil {
		return "", err
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	digest := argon2.IDKey([]byte(password), salt, timeCost, memoryKiB, threads, keyLen)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", memoryKiB, timeCost, threads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(digest)), nil
}

func Verify(encoded, password string) bool {
	params, salt, want, ok := parse(encoded)
	if !ok {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, params.time, params.memory, params.threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

type parameters struct {
	memory  uint32
	time    uint32
	threads uint8
}

func parse(encoded string) (parameters, []byte, []byte, bool) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != "v=19" {
		return parameters{}, nil, nil, false
	}
	var p parameters
	for _, field := range strings.Split(parts[3], ",") {
		kv := strings.SplitN(field, "=", 2)
		if len(kv) != 2 {
			return parameters{}, nil, nil, false
		}
		n, err := strconv.ParseUint(kv[1], 10, 32)
		if err != nil {
			return parameters{}, nil, nil, false
		}
		switch kv[0] {
		case "m":
			p.memory = uint32(n)
		case "t":
			p.time = uint32(n)
		case "p":
			if n > 255 {
				return parameters{}, nil, nil, false
			}
			p.threads = uint8(n)
		default:
			return parameters{}, nil, nil, false
		}
	}
	if p.memory < 8*1024 || p.memory > 1024*1024 || p.time == 0 || p.time > 10 || p.threads == 0 || p.threads > 16 {
		return parameters{}, nil, nil, false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 8 || len(salt) > 64 {
		return parameters{}, nil, nil, false
	}
	digest, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(digest) < 16 || len(digest) > 64 {
		return parameters{}, nil, nil, false
	}
	return p, salt, digest, true
}
