package domain

import (
	"errors"
	"time"
)

const (
	StatusPending  Status = "pending"
	StatusVerified Status = "verified"
	StatusFailed   Status = "failed"

	MaxDomainLength         = 253
	VerificationTXTPrefix   = "_urlshortener-verify."
	VerificationTokenPrefix = "sus-verify="
)

type Status string

var (
	ErrNotFound       = errors.New("custom domain tidak ditemukan")
	ErrForbidden      = errors.New("anda tidak memiliki izin untuk mengelola custom domain ini")
	ErrDomainTaken    = errors.New("custom domain sudah terdaftar oleh akun lain")
	ErrInvalidDomain  = errors.New("format custom domain tidak valid")
	ErrReservedDomain = errors.New("domain ini dicadangkan oleh sistem dan tidak dapat didaftarkan")
	ErrNotVerified    = errors.New("custom domain belum terverifikasi")
)

type CustomDomain struct {
	ID                string     `json:"id"`
	UserID            string     `json:"userId"`
	Domain            string     `json:"domain"`
	Status            Status     `json:"status"`
	VerificationToken string     `json:"-"`
	VerificationHost  string     `json:"verificationHost"`
	VerificationValue string     `json:"verificationValue"`
	VerifiedAt        *time.Time `json:"verifiedAt,omitempty"`
	LastCheckedAt     *time.Time `json:"lastCheckedAt,omitempty"`
	LastError         *string    `json:"lastError,omitempty"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
}

func (d *CustomDomain) populateVerificationFields() {
	d.VerificationHost = VerificationTXTPrefix + d.Domain
	d.VerificationValue = d.VerificationToken
}

type CreateRequest struct {
	Domain string `json:"domain"`
}

type CreateResponse struct {
	Message string       `json:"message"`
	Domain  CustomDomain `json:"domain"`
}

type VerifyResponse struct {
	Message  string       `json:"message"`
	Verified bool         `json:"verified"`
	Domain   CustomDomain `json:"domain"`
}

type ListResponse struct {
	Domains []CustomDomain `json:"domains"`
}

type DetailResponse struct {
	Domain CustomDomain `json:"domain"`
}

type MessageResponse struct {
	Message string `json:"message"`
}
