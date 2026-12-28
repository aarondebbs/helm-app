package main

import (
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

// macOS remembers the Screen Recording and Accessibility permissions together with the signature of the app they were
// given to. Without a certificate every build counts as another app, and the permissions are gone after each update. A
// certificate of our own is enough to avoid that: it does not have to be known to Apple, it only has to stay the same. It
// is derived from the release key, so there is no second secret to keep, and nothing to lose or renew.

const macIdentityInfo = "helm mac app signing certificate v1/"

// macPrime returns the first prime of a sequence that depends only on the seed and the label.
func macPrime(seed []byte, label string) (*big.Int, error) {
	one, e := big.NewInt(1), big.NewInt(65537)
	for i := uint32(0); i < 100000; i++ {
		b, err := hkdf.Key(sha256.New, seed, nil, macIdentityInfo+label+string(binary.BigEndian.AppendUint32(nil, i)), 128)
		if err != nil {
			return nil, err
		}
		b[0] |= 0xC0 // so that the product of two has 2048 bits
		b[127] |= 1
		p := new(big.Int).SetBytes(b)
		if p.ProbablyPrime(32) && new(big.Int).GCD(nil, nil, e, new(big.Int).Sub(p, one)).Cmp(one) == 0 {
			return p, nil
		}
	}
	return nil, errors.New("no prime found")
}

func macKeyAndCert(release ed25519.PrivateKey) (*rsa.PrivateKey, []byte, error) {
	p, err := macPrime(release.Seed(), "p")
	if err != nil {
		return nil, nil, err
	}
	q, err := macPrime(release.Seed(), "q")
	if err != nil {
		return nil, nil, err
	}
	one := big.NewInt(1)
	phi := new(big.Int).Mul(new(big.Int).Sub(p, one), new(big.Int).Sub(q, one))
	key := &rsa.PrivateKey{PublicKey: rsa.PublicKey{N: new(big.Int).Mul(p, q), E: 65537},
		D: new(big.Int).ModInverse(big.NewInt(65537), phi), Primes: []*big.Int{p, q}}
	key.Precompute()
	if err := key.Validate(); err != nil {
		return nil, nil, err
	}
	// Every field is fixed, and this kind of signature has no random part. Changing anything here costs every Mac its
	// permissions once.
	t := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Helm Cloud Mac app"},
		NotBefore:             time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(2049, 1, 1, 0, 0, 0, 0, time.UTC),
		SignatureAlgorithm:    x509.SHA256WithRSA,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
	return key, der, err
}

func macIdentity(args []string) error {
	fs := flag.NewFlagSet("mac-identity", flag.ExitOnError)
	key := fs.String("key", "release.key", "private key file")
	out := fs.String("out", "", "directory for mac.key and mac.crt")
	_ = fs.Parse(args)
	if *out == "" {
		return errors.New("-out is required")
	}
	priv, err := loadKey(*key)
	if err != nil {
		return err
	}
	k, der, err := macKeyAndCert(priv)
	if err != nil {
		return err
	}
	kb := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)})
	if err := os.WriteFile(filepath.Join(*out, "mac.key"), kb, 0o600); err != nil {
		return err
	}
	cb := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(filepath.Join(*out, "mac.crt"), cb, 0o644); err != nil {
		return err
	}
	fmt.Printf("certificate sha256 %x\n", sha256.Sum256(der))
	return nil
}
