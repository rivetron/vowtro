package connector

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// A setting can name a secret, such as $(shop-password), instead of holding it. The value is then a file in a folder
// that the company's own secret store fills. It is read each time Vowtro connects, so a changed password works at once.
var secretName = regexp.MustCompile(`\$\(([A-Za-z0-9][A-Za-z0-9._-]{0,99})\)`)

func (o Options) fill(text string, escape bool) (string, error) {
	var failed error
	out := secretName.ReplaceAllStringFunc(text, func(found string) string {
		name := found[2 : len(found)-1]
		value, err := readSecret(o.SecretsDir, name)
		if err != nil {
			failed = err
			return ""
		}
		if escape {
			// QueryEscape writes a space as +, which only means a space in one part of an address.
			return strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
		}
		return value
	})
	return out, failed
}

func readSecret(dir, name string) (string, error) {
	if dir == "" {
		return "", fmt.Errorf("$(%s) needs a folder with secrets; whoever runs Vowtro sets VOWTRO_SECRETS_DIR", name)
	}
	b, err := os.ReadFile(filepath.Join(dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("there is no secret called %s in the folder with secrets", name)
	}
	if err != nil {
		return "", fmt.Errorf("the secret %s cannot be read", name)
	}
	value := strings.TrimRight(string(b), "\r\n")
	if value == "" {
		return "", fmt.Errorf("the secret %s is empty", name)
	}
	return value, nil
}

// fillConfig puts secrets into the settings that may hold one: an address, a signing secret and headers.
func (o Options) fillConfig(config json.RawMessage) (json.RawMessage, error) {
	if !secretName.Match(config) {
		return config, nil
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(config, &all); err != nil {
		return nil, err
	}
	put := func(in map[string]json.RawMessage, key string, escape bool) error {
		var text string
		if json.Unmarshal(in[key], &text) != nil {
			return nil
		}
		text, err := o.fill(text, escape)
		if err != nil {
			return err
		}
		in[key], err = json.Marshal(text)
		return err
	}
	if err := errors.Join(put(all, "dsn", true), put(all, "secret", false)); err != nil {
		return nil, err
	}
	var headers map[string]json.RawMessage
	if json.Unmarshal(all["headers"], &headers) == nil && headers != nil {
		for name := range headers {
			if err := put(headers, name, false); err != nil {
				return nil, err
			}
		}
		var err error
		if all["headers"], err = json.Marshal(headers); err != nil {
			return nil, err
		}
	}
	return json.Marshal(all)
}
