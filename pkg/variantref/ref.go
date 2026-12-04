// Package variantref implements the private wire format shared with the search engine.
package variantref

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

// Пределы проводного формата и пакетного импорта.
const (
	MaxTupleBytes = 4096
	MaxRefBytes   = 6400
	MaxBatch      = 200
)

// ErrInvalid означает недействительную или несовместимую ссылку.
var ErrInvalid = errors.New("invalid variant source reference")

// Axis описывает тип, единицу и источник значений оси.
type Axis struct {
	Code       string
	Type       string
	Unit       string
	Dictionary string
}

// Coordinate содержит типизированное значение канонического кортежа.
type Coordinate struct {
	Code  string `json:"code"`
	Kind  string `json:"kind"`
	Value string `json:"value"`
	Shade string `json:"shade,omitempty"`
}

// Source связывает ссылку с версией и кортежем конкретного SKU.
type Source struct {
	TaxonomyVersion int64  `json:"r"`
	ID              string `json:"i"`
	Tuple           string `json:"t"`
	Version         int64  `json:"v"`
	Scope           string `json:"s"`
}

type sourceWire struct {
	TaxonomyVersion int64           `json:"r"`
	ID              string          `json:"i"`
	Tuple           json.RawMessage `json:"t"`
	Version         int64           `json:"v"`
	Scope           string          `json:"s"`
}

// Codec шифрует и подписывает ссылки для получателя и номера товара.
type Codec struct {
	aead cipher.AEAD
}

// Scope вычисляет ключ совместимости упорядоченных осей.
func Scope(axes []Axis) string {
	if len(axes) == 0 {
		return ""
	}
	body, _ := json.Marshal(axes)
	digest := sha256.Sum256(body)
	return hex.EncodeToString(digest[:])
}

// New выводит отдельный ключ ссылок из служебного токена поиска.
func New(secret string) Codec {
	if secret == "" {
		return Codec{}
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("proshop:variant-source:v1"))
	block, _ := aes.NewCipher(mac.Sum(nil))
	aead, _ := cipher.NewGCM(block)
	return Codec{aead: aead}
}

// Seal выдаёт непрозрачную ссылку, связанную с получателем и номером.
func (c Codec) Seal(tenant, item string, source Source) (string, error) {
	if c.aead == nil || !source.valid() {
		return "", ErrInvalid
	}
	wire := sourceWire{
		TaxonomyVersion: source.TaxonomyVersion,
		ID:              source.ID,
		Tuple:           json.RawMessage(source.Tuple),
		Version:         source.Version,
		Scope:           source.Scope,
	}
	body, err := json.Marshal(wire)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ref := base64.RawURLEncoding.EncodeToString(c.aead.Seal(nonce, nonce, body, contextKey(tenant, item)))
	if len(ref) > MaxRefBytes {
		return "", ErrInvalid
	}
	return ref, nil
}

// Open проверяет целостность и принадлежность ссылки.
func (c Codec) Open(tenant, item, ref string) (Source, error) {
	if c.aead == nil || len(ref) > MaxRefBytes {
		return Source{}, ErrInvalid
	}
	data, err := base64.RawURLEncoding.DecodeString(ref)
	if err != nil || len(data) < c.aead.NonceSize() {
		return Source{}, ErrInvalid
	}
	nonce, encrypted := data[:c.aead.NonceSize()], data[c.aead.NonceSize():]
	body, err := c.aead.Open(nil, nonce, encrypted, contextKey(tenant, item))
	var wire sourceWire
	if err != nil || json.Unmarshal(body, &wire) != nil {
		return Source{}, ErrInvalid
	}
	source := Source{
		TaxonomyVersion: wire.TaxonomyVersion,
		ID:              wire.ID,
		Tuple:           string(wire.Tuple),
		Version:         wire.Version,
		Scope:           wire.Scope,
	}
	if !source.valid() {
		return Source{}, ErrInvalid
	}
	return source, nil
}

func (s Source) valid() bool {
	return s.ID != "" && s.Version > 0 && s.TaxonomyVersion > 0 && len(s.Scope) == 64 &&
		len(s.Tuple) > 0 && len(s.Tuple) <= MaxTupleBytes
}

func contextKey(tenant, item string) []byte {
	return []byte(tenant + "\x00" + item)
}

// DecodeID извлекает составной идентификатор SKU.
func DecodeID(id string) (string, string, bool) {
	// SKU IDs are two URL-safe base64 components separated by a dot.
	tenantKey, productKey, ok := strings.Cut(id, ".")
	if !ok || tenantKey == "" || productKey == "" {
		return "", "", false
	}
	tenant, tenantErr := base64.RawURLEncoding.DecodeString(tenantKey)
	product, productErr := base64.RawURLEncoding.DecodeString(productKey)
	return string(tenant), string(product), tenantErr == nil && productErr == nil
}

// ColorChoiceKey кодирует пару базового цвета и нормализованного оттенка.
func ColorChoiceKey(base, normalizedShade string) string {
	digest := sha256.Sum256([]byte(base + "\x00" + normalizedShade))
	return base64.RawURLEncoding.EncodeToString(digest[:])
}
