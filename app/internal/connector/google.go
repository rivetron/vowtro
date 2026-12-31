package connector

import (
	"context"
	"encoding/base64"
	"errors"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

// googleToken reads the service account's key from the password of the address. The key can name another place to fetch
// a token from, and that is ignored.
func googleToken(w *web, scope string) (oauth2.TokenSource, error) {
	key, err := base64.StdEncoding.DecodeString(w.a.password)
	if err != nil {
		return nil, errors.New("write the service account's key file in base64, in place of the password")
	}
	cfg, err := google.JWTConfigFromJSON(key, scope)
	if err != nil {
		return nil, errors.New("the service account's key is not a key file from Google")
	}
	cfg.TokenURL = google.JWTTokenURL
	return cfg.TokenSource(context.WithValue(context.Background(), oauth2.HTTPClient, w.client)), nil
}
