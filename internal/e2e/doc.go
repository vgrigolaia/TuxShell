// Package e2e holds the end-to-end encryption for TuxShell sync: account keys, item encryption and vault key
// sharing. The sync server only ever sees what this package produces.
//
// Post-quantum choices (see the private server repo's DESIGN.md, section 4.4):
//   - Public-key encryption (sharing a vault key with a member) uses HPKE (RFC 9180) with the hybrid
//     ML-KEM-768 + X25519 KEM (X-Wing). Data recorded today stays safe if X25519 is broken later
//     ("harvest now, decrypt later"), and stays safe if ML-KEM turns out weak, because both must be broken.
//   - Symmetric keys are 256 bits everywhere (XChaCha20-Poly1305, HKDF-SHA-256 outputs, the Secret Key), which
//     keeps a 128-bit margin against Grover's algorithm.
//   - Every ciphertext and key blob starts with a version byte, so algorithms can be replaced without guessing.
package e2e
