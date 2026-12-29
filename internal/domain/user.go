package domain

import "time"

type User struct {
	ID                  string    `json:"id"`
	Username            string    `json:"username"`
	FirstName           string    `json:"first_name"`
	LastName            string    `json:"last_name"`
	Role                string    `json:"role"`
	MustChangePassword  bool      `json:"must_change_password"`
	TOTPEnabled         bool      `json:"totp_enabled"`
	PasskeyEnabled      bool      `json:"passkey_enabled"`
	MFAVerified         bool      `json:"mfa_verified"`
	MFAVerifiedRecently bool      `json:"mfa_verified_recently"`
	CreatedAt           time.Time `json:"created_at"`
}
