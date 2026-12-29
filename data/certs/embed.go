// Package certs embeds fallback self-signed TLS certificates for local HTTPS
// development when no external certificate and key pair are configured.
package certs

import "embed"

// CertFS contains the embedded development CA certificate and localhost TLS
// certificate/key pair.
//
//go:embed ca.cert.pem
//go:embed localhost.cert.pem
//go:embed localhost.key.pem
var CertFS embed.FS
