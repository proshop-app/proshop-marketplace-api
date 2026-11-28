// Package operator — служебная учётная запись платформы.
package operator

import (
	"crypto/sha256"
	"encoding/hex"
)

// Role — единственная роль с доступом к операторским операциям.
const Role = "operator"

// Principal — безопасное представление учётной записи, без секретов.
type Principal struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

// Require проверяет роль также при непосредственном вызове сценария.
func Require(p Principal) error {
	if p.ID == "" {
		return ErrUnauthorized
	}
	if p.Role != Role {
		return ErrForbidden
	}
	return nil
}

// Hash вычисляет отпечаток для ключей входа оператора.
func Hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
