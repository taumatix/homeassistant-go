// Package testpki makes the certificates the TLS and mutual-TLS tests need:
// a certificate authority, a server certificate for localhost signed by it,
// a client certificate signed by it, and a client certificate from a second
// authority nobody trusts. Every key is generated when asked for and is
// worthless outside a test.
//
// cmd/gen writes a set to disk for the Mosquitto image of `make integration`,
// which cannot generate them itself.
package testpki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

// ClientCommonName is the subject common name of the trusted client
// certificate. Mosquitto's use_identity_as_username turns it into the user
// name, so the integration tests can see the certificate was used.
const ClientCommonName = "homeassistant-go-client"

// PKI is one generated set.
type PKI struct {
	CA        Pair
	Server    Pair
	Client    Pair
	Untrusted Pair // signed by an authority that is not CA
}

// Pair is a certificate with its key, both PEM.
type Pair struct {
	CertPEM, KeyPEM []byte
	cert            *x509.Certificate
	key             *ecdsa.PrivateKey
}

// TLSCertificate returns the pair as crypto/tls uses it.
func (p Pair) TLSCertificate() tls.Certificate {
	c, err := tls.X509KeyPair(p.CertPEM, p.KeyPEM)
	if err != nil {
		panic(err) // generated just above, so only a bug here gets this far
	}
	return c
}

// Pool returns a pool trusting the pair's certificate.
func (p Pair) Pool() *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AddCert(p.cert)
	return pool
}

// Generate makes a new set, valid from an hour ago (for clock skew) until
// validFor from now.
func Generate(validFor time.Duration) (*PKI, error) {
	now := time.Now()
	notBefore, notAfter := now.Add(-time.Hour), now.Add(validFor)

	ca, err := issue(&x509.Certificate{
		Subject:               pkix.Name{CommonName: "homeassistant-go test CA"},
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}, nil, notBefore, notAfter)
	if err != nil {
		return nil, err
	}
	server, err := issue(&x509.Certificate{
		Subject:     pkix.Name{CommonName: "localhost"},
		DNSNames:    []string{"localhost", "mqtt"},
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}, &ca, notBefore, notAfter)
	if err != nil {
		return nil, err
	}
	client, err := issue(clientTemplate(ClientCommonName), &ca, notBefore, notAfter)
	if err != nil {
		return nil, err
	}
	stranger, err := issue(&x509.Certificate{
		Subject:               pkix.Name{CommonName: "untrusted test CA"},
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}, nil, notBefore, notAfter)
	if err != nil {
		return nil, err
	}
	untrusted, err := issue(clientTemplate("untrusted-client"), &stranger, notBefore, notAfter)
	if err != nil {
		return nil, err
	}
	return &PKI{CA: ca, Server: server, Client: client, Untrusted: untrusted}, nil
}

// ServerTLS is the broker side: the server certificate, and, when
// requireClientCert, mutual TLS against CA.
func (p *PKI) ServerTLS(requireClientCert bool) *tls.Config {
	cfg := &tls.Config{
		Certificates: []tls.Certificate{p.Server.TLSCertificate()},
		MinVersion:   tls.VersionTLS12,
	}
	if requireClientCert {
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
		cfg.ClientCAs = p.CA.Pool()
	}
	return cfg
}

// WriteFiles writes ca.crt, server.crt, server.key, client.crt, client.key,
// untrusted.crt and untrusted.key into dir.
func (p *PKI) WriteFiles(dir string) error {
	files := map[string][]byte{
		"ca.crt":        p.CA.CertPEM,
		"server.crt":    p.Server.CertPEM,
		"server.key":    p.Server.KeyPEM,
		"client.crt":    p.Client.CertPEM,
		"client.key":    p.Client.KeyPEM,
		"untrusted.crt": p.Untrusted.CertPEM,
		"untrusted.key": p.Untrusted.KeyPEM,
	}
	for name, data := range files {
		// 0644, keys included: Mosquitto reads them as another user inside
		// its image, and these keys protect nothing.
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func clientTemplate(commonName string) *x509.Certificate {
	return &x509.Certificate{
		Subject:     pkix.Name{CommonName: commonName},
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
}

// issue signs template with parent, or self-signs it when parent is nil.
func issue(template *x509.Certificate, parent *Pair, notBefore, notAfter time.Time) (Pair, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Pair{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return Pair{}, err
	}
	template.SerialNumber = serial
	template.NotBefore, template.NotAfter = notBefore, notAfter

	signer, signerCert := key, template
	if parent != nil {
		signer, signerCert = parent.key, parent.cert
	}
	der, err := x509.CreateCertificate(rand.Reader, template, signerCert, &key.PublicKey, signer)
	if err != nil {
		return Pair{}, fmt.Errorf("testpki: %s: %w", template.Subject.CommonName, err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return Pair{}, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return Pair{}, err
	}
	return Pair{
		CertPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		KeyPEM:  pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}),
		cert:    cert,
		key:     key,
	}, nil
}
