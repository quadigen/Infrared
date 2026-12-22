package libs

import (
	"encoding/hex"
	"testing"
	"testing/fstest"

	"github.com/Leoj030/go-luau/vm"
	"infrared/processor"
)

func TestCryptoHashesAndHMAC(t *testing.T) {
	crypto := NewCryptoLibrary()

	if got, want := crypto.SHA256("abc"), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"; got != want {
		t.Fatalf("SHA256 = %s, want %s", got, want)
	}
	if got, want := crypto.SHA512("abc"), "ddaf35a193617abacc417349ae20413112e6fa4e89a97ea20a9eeee64b55d39a2192992a274fc1a836ba3c23a3feebbd454d4423643ce80e2a9ac94fa54ca49f"; got != want {
		t.Fatalf("SHA512 = %s, want %s", got, want)
	}
	if got, want := crypto.HMACSHA256("The quick brown fox jumps over the lazy dog", "key"), "f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8"; got != want {
		t.Fatalf("HMACSHA256 = %s, want %s", got, want)
	}
	if !crypto.ConstantTimeCompare("same", "same") || crypto.ConstantTimeCompare("same", "different") {
		t.Fatal("constantTimeCompare returned an incorrect result")
	}
}

func TestCryptoRandomAndAESGCM(t *testing.T) {
	crypto := NewCryptoLibrary()

	random, err := crypto.RandomBytes(32)
	if err != nil {
		t.Fatal(err)
	}
	if len(random) != 32 {
		t.Fatalf("random byte length = %d, want 32", len(random))
	}
	hexValue, err := crypto.RandomHex(16)
	if err != nil {
		t.Fatal(err)
	}
	if decoded, err := hex.DecodeString(hexValue); err != nil || len(decoded) != 16 {
		t.Fatalf("random hex is invalid: %q (%v)", hexValue, err)
	}
	if _, err := crypto.RandomBytes(0); err == nil {
		t.Fatal("expected zero-length random request to fail")
	}

	key := string(make([]byte, 32))
	encrypted, err := crypto.AESGCMEncrypt("secret payload", key)
	if err != nil {
		t.Fatal(err)
	}
	decrypted, err := crypto.AESGCMDecrypt(encrypted, key)
	if err != nil {
		t.Fatal(err)
	}
	if decrypted != "secret payload" {
		t.Fatalf("decrypted payload = %q", decrypted)
	}

	tampered := encrypted[:len(encrypted)-4] + "AAAA"
	if _, err := crypto.AESGCMDecrypt(tampered, key); err == nil {
		t.Fatal("expected tampered ciphertext to fail authentication")
	}
	if _, err := crypto.AESGCMEncrypt("text", "bad key"); err == nil {
		t.Fatal("expected invalid AES key length to fail")
	}
}

func TestCryptoEd25519(t *testing.T) {
	crypto := NewCryptoLibrary()
	keys, err := crypto.GenerateEd25519KeyPair()
	if err != nil {
		t.Fatal(err)
	}

	signature, err := crypto.SignEd25519("message", keys["privateKey"])
	if err != nil {
		t.Fatal(err)
	}
	valid, err := crypto.VerifyEd25519("message", signature, keys["publicKey"])
	if err != nil {
		t.Fatal(err)
	}
	if !valid {
		t.Fatal("signature should verify")
	}
	valid, err = crypto.VerifyEd25519("modified", signature, keys["publicKey"])
	if err != nil {
		t.Fatal(err)
	}
	if valid {
		t.Fatal("modified message must not verify")
	}
	if _, err := crypto.SignEd25519("message", "invalid"); err == nil {
		t.Fatal("expected malformed private key to fail")
	}
}

func TestCryptoCanBeUsedFromLuau(t *testing.T) {
	runtime, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()

	registry := processor.NewRegistry()
	if err := registry.Register("@infrared/crypto", NewCryptoLibrary()); err != nil {
		t.Fatal(err)
	}
	if err := registry.InstallWithRequire(runtime, fstest.MapFS{}); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Do(`
local crypto = require("@infrared/crypto")

assert(crypto.sha256("abc") == "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")
assert(#crypto.randomBytes(24) == 24)
assert(#crypto.randomHex(16) == 32)
assert(#crypto.hmacSHA256("message", "key") == 64)

local keys = crypto.generateEd25519KeyPair()
local signature = crypto.signEd25519("hello", keys.privateKey)
assert(crypto.verifyEd25519("hello", signature, keys.publicKey))
assert(not crypto.verifyEd25519("goodbye", signature, keys.publicKey))

local key = string.rep("\0", 32)
local encrypted = crypto.aesGCMEncrypt("secret", key)
assert(crypto.aesGCMDecrypt(encrypted, key) == "secret")
`); err != nil {
		t.Fatal(err)
	}
}
