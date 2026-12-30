package owner

// Entry codes are encrypted with the key that protects the owners' own
// viewing codes, so that one key is rotated for both.

// KeyID names the key that Seal uses.
func (o *Origin) KeyID() string { return o.app.Service.Sealer.KeyID() }

// Seal encrypts a text and binds it to what it is about.
func (o *Origin) Seal(plain, about []byte) []byte { return o.app.Service.Sealer.Seal(plain, about) }

// Open decrypts what Seal made, also under a retired key.
func (o *Origin) Open(key string, sealed, about []byte) ([]byte, error) {
	return o.app.Service.Sealer.Open(key, sealed, about)
}
