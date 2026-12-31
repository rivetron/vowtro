//go:build !ee

package main

import "errors"

func (v *vowtro) growth() error {
	return errors.New("the pretend company shows everything Vowtro can do, so it needs the commercial edition; that is free to try on your own machine: build both with -tags ee")
}
