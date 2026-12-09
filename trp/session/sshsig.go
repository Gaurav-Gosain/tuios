package session

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"errors"

	"golang.org/x/crypto/ssh"
)

// Namespace is the sshsig namespace of a TRP key proof. A signature made for
// another use, such as git commit signing, has another namespace and does
// not verify here.
const Namespace = "tuios-trp-auth"

// ExporterLabel is the TLS exporter label (RFC 8446 section 7.5) of the value
// a client signs. The value is unique to one connection, so a proof cannot be
// replayed on another connection.
const ExporterLabel = "EXPORTER-tuios-auth"

// ExporterLen is the length of the exported value.
const ExporterLen = 32

var sshsigMagic = []byte("SSHSIG")

var (
	// ErrBadSignature reports an sshsig blob that does not parse or does not
	// verify.
	ErrBadSignature = errors.New("trp: the key proof does not verify")
)

func appendSSHString(b, s []byte) []byte {
	b = binary.BigEndian.AppendUint32(b, uint32(len(s)))
	return append(b, s...)
}

func readSSHString(b []byte) ([]byte, []byte, bool) {
	if len(b) < 4 {
		return nil, nil, false
	}
	n := binary.BigEndian.Uint32(b)
	if uint64(n) > uint64(len(b)-4) {
		return nil, nil, false
	}
	return b[4 : 4+n], b[4+n:], true
}

func signedData(namespace, hashAlg string, digest []byte) []byte {
	b := append([]byte(nil), sshsigMagic...)
	b = appendSSHString(b, []byte(namespace))
	b = appendSSHString(b, nil)
	b = appendSSHString(b, []byte(hashAlg))
	return appendSSHString(b, digest)
}

// SignProof signs msg in the sshsig format (OpenSSH PROTOCOL.sshsig) with
// SHA-512, under Namespace. An RSA key signs with rsa-sha2-512, never SHA-1.
func SignProof(signer ssh.Signer, msg []byte) ([]byte, error) {
	digest := sha512.Sum512(msg)
	data := signedData(Namespace, "sha512", digest[:])
	var sig *ssh.Signature
	var err error
	if signer.PublicKey().Type() == ssh.KeyAlgoRSA {
		as, ok := signer.(ssh.AlgorithmSigner)
		if !ok {
			return nil, errors.New("trp: this RSA key cannot sign with SHA-2")
		}
		sig, err = as.SignWithAlgorithm(rand.Reader, data, ssh.KeyAlgoRSASHA512)
	} else {
		sig, err = signer.Sign(rand.Reader, data)
	}
	if err != nil {
		return nil, err
	}
	b := append([]byte(nil), sshsigMagic...)
	b = binary.BigEndian.AppendUint32(b, 1)
	b = appendSSHString(b, signer.PublicKey().Marshal())
	b = appendSSHString(b, []byte(Namespace))
	b = appendSSHString(b, nil)
	b = appendSSHString(b, []byte("sha512"))
	return appendSSHString(b, ssh.Marshal(sig)), nil
}

// VerifyProof checks an sshsig blob over msg under Namespace and returns the
// key that made it. It refuses certificates, SHA-1 RSA signatures, other
// namespaces and trailing bytes.
func VerifyProof(blob, msg []byte) (ssh.PublicKey, error) {
	pub, hashAlg, sigBytes, err := parseProof(blob)
	if err != nil {
		return nil, err
	}
	var digest []byte
	switch string(hashAlg) {
	case "sha512":
		d := sha512.Sum512(msg)
		digest = d[:]
	case "sha256":
		d := sha256.Sum256(msg)
		digest = d[:]
	default:
		return nil, ErrBadSignature
	}
	sig := new(ssh.Signature)
	if err := ssh.Unmarshal(sigBytes, sig); err != nil {
		return nil, ErrBadSignature
	}
	if pub.Type() == ssh.KeyAlgoRSA && sig.Format != ssh.KeyAlgoRSASHA256 && sig.Format != ssh.KeyAlgoRSASHA512 {
		return nil, ErrBadSignature
	}
	if err := pub.Verify(signedData(Namespace, string(hashAlg), digest), sig); err != nil {
		return nil, ErrBadSignature
	}
	return pub, nil
}

func proofKey(blob []byte) (ssh.PublicKey, error) {
	pub, _, _, err := parseProof(blob)
	return pub, err
}

func parseProof(blob []byte) (pub ssh.PublicKey, hashAlg, sigBytes []byte, err error) {
	if !bytes.HasPrefix(blob, sshsigMagic) || len(blob) < len(sshsigMagic)+4 {
		return nil, nil, nil, ErrBadSignature
	}
	b := blob[len(sshsigMagic):]
	if binary.BigEndian.Uint32(b) != 1 {
		return nil, nil, nil, ErrBadSignature
	}
	b = b[4:]
	var pubBytes, ns, reserved []byte
	var ok bool
	for _, dst := range []*[]byte{&pubBytes, &ns, &reserved, &hashAlg, &sigBytes} {
		if *dst, b, ok = readSSHString(b); !ok {
			return nil, nil, nil, ErrBadSignature
		}
	}
	if len(b) != 0 || string(ns) != Namespace || len(reserved) != 0 {
		return nil, nil, nil, ErrBadSignature
	}
	pub, err = ssh.ParsePublicKey(pubBytes)
	if err != nil {
		return nil, nil, nil, ErrBadSignature
	}
	if _, isCert := pub.(*ssh.Certificate); isCert {
		return nil, nil, nil, ErrBadSignature
	}
	return pub, hashAlg, sigBytes, nil
}
