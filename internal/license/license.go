// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package license is the library's side of the license (docs/license.md):
// its key, the words that bring it back, the calls to the license server and
// the permits it hands out.
package license

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// Seed is the library's 128 random bits: the key is made from it, and the
// Recovery Kit writes it as words.
type Seed [16]byte

// Key is the library's P-256 key, which signs its calls to the server.
type Key struct {
	private *ecdsa.PrivateKey
	public  []byte // uncompressed, 04‖X‖Y
}

// NewKey is the key of seed: the same seed, the same key, on any computer.
func NewKey(seed Seed) (*Key, error) {
	// A scalar of 0 or past the curve's order is no key: the next 32 bytes
	// of the same stream are tried.
	for n := 32; n <= 255*sha256.Size; n += 32 {
		stream, err := hkdf.Key(sha256.New, seed[:], nil, "homewend license v1", n)
		if err != nil {
			return nil, err
		}
		private, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), stream[n-32:])
		if err != nil {
			continue
		}
		public, err := private.PublicKey.Bytes()
		return &Key{private, public}, err
	}
	return nil, errors.New("no key in the seed's stream")
}

// ID is the library id: what the server knows the library by.
func (k *Key) ID() string {
	sum := sha256.Sum256(k.public)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// wordlist is BIP39's English list (NOTICE).
//
//go:embed english.txt
var wordlist string

var words = strings.Fields(wordlist)

// ErrBadWords is words that are not a seed: one not in the list, not 12 of
// them, or one mistyped into another word of the list.
var ErrBadWords = errors.New("these are not the 12 words of a Recovery Kit")

// SeedWords is seed as BIP39's 12 words: its 128 bits and 4 of their
// SHA-256, 11 bits a word.
func SeedWords(seed Seed) []string {
	sum := sha256.Sum256(seed[:])
	bits := append(seed[:], sum[0])
	out := make([]string, 12)
	for i := range out {
		out[i] = words[bitsAt(bits, i*11)]
	}
	return out
}

// IsWord says whether w is a word of a Recovery Kit, as typed: any case.
func IsWord(w string) bool {
	_, ok := slices.BinarySearch(words, strings.ToLower(w))
	return ok
}

// SeedFromWords is the seed the 12 words of SeedWords write.
func SeedFromWords(said []string) (Seed, error) {
	var seed Seed
	if len(said) != 12 {
		return seed, ErrBadWords
	}
	bits := make([]byte, 17)
	for i, w := range said {
		n, ok := slices.BinarySearch(words, strings.ToLower(w))
		if !ok {
			return seed, ErrBadWords
		}
		for b := range 11 {
			if n>>(10-b)&1 == 1 {
				bits[(i*11+b)/8] |= 0x80 >> ((i*11 + b) % 8)
			}
		}
	}
	copy(seed[:], bits)
	if sum := sha256.Sum256(seed[:]); sum[0]>>4 != bits[16]>>4 {
		return seed, ErrBadWords
	}
	return seed, nil
}

// bitsAt is the 11 bits of b from bit at, first bit highest.
func bitsAt(b []byte, at int) int {
	n := 0
	for i := at; i < at+11; i++ {
		n = n<<1 | int(b[i/8]>>(7-i%8)&1)
	}
	return n
}

// Permit is what the desktop reads of a permit: whose it is and when it
// ends. Its signature is the phone's to check, never the desktop's.
type Permit struct {
	Phone   string `json:"phone"`
	Library string `json:"library"`
	Exp     int64  `json:"exp"`
}

// ReadPermit reads permit's payload.
func ReadPermit(permit string) (Permit, error) {
	var p Permit
	parts := strings.Split(permit, ".")
	if len(parts) != 3 || parts[0] != "hw1" {
		return p, errors.New("not a permit")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return p, err
	}
	return p, json.Unmarshal(payload, &p)
}
