package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"fmt"
	"testing"
)

// The certificate must never change: every Mac would lose the permissions of the app.
func TestMacIdentityStaysTheSame(t *testing.T) {
	release := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, ed25519.SeedSize))
	_, der, err := macKeyAndCert(release)
	if err != nil {
		t.Fatal(err)
	}
	const want = "c1dd5b521ba9e8db399162f2f4bce44a82b9b5cbcc104bbcfbc103b7664a1ae2"
	if got := fmt.Sprintf("%x", sha256.Sum256(der)); got != want {
		t.Errorf("the certificate for the test key is now %s", got)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil || c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature) != nil || c.PublicKey == nil {
		t.Errorf("not a good certificate: %v", err)
	}
	_, other, _ := macKeyAndCert(ed25519.NewKeyFromSeed(bytes.Repeat([]byte{8}, ed25519.SeedSize)))
	if bytes.Equal(der, other) {
		t.Error("another release key gives the same certificate")
	}
}
