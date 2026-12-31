// Part of the commercial edition of Vowtro, not under the AGPL: see LICENSING.md.

//go:build ee

// Command licence makes the keys customers paste under Settings, Plan. Run it on your own machine; it is
// not part of the image.
//
//	licence new-pair                                              print a new private and public key
//	licence issue -company Shopwell -install 0123456789ABCDEF -plan starter -days 365 [-team-tools] [-extra-sites 2]
//
// issue reads the private key from VOWTRO_LICENCE_PRIVATE_KEY. Keep it in a password manager, never in the
// repository: anyone who has it can make licences.
package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"os"
	"regexp"
	"slices"
	"time"

	"github.com/rivetron/vowtro/internal/core"
	"github.com/rivetron/vowtro/internal/licence"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "licence:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	encode := base64.StdEncoding.EncodeToString
	if len(args) == 1 && args[0] == "new-pair" {
		public, private, err := ed25519.GenerateKey(nil)
		if err != nil {
			return err
		}
		fmt.Printf("private, keep secret:      %s\npublic, LICENCE_KEY build arg: %s\n", encode(private.Seed()), encode(public))
		return nil
	}
	if len(args) == 0 || args[0] != "issue" {
		return errors.New("use new-pair or issue")
	}
	flags := flag.NewFlagSet("issue", flag.ContinueOnError)
	company := flags.String("company", "", "who the licence is for")
	plan := flags.String("plan", "", "starter, growth or enterprise")
	install := flags.String("install", "", "the installation's code, from Settings, Plan")
	days := flags.Int("days", 365, "how long it lasts")
	tools := flags.Bool("team-tools", false, "add-on: Slack, Teams and the other team tools")
	sites := flags.Int("extra-sites", 0, "add-on: websites on top of the plan's own")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if *company == "" || *days < 1 || *plan == "free" || !slices.ContainsFunc(core.Plans, func(p core.Plan) bool { return p.Key == *plan }) {
		return errors.New("give a company, a paid plan and a number of days")
	}
	if *sites < 0 || *plan != "starter" && (*tools || *sites > 0) {
		return errors.New("add-ons are for the starter plan; the others already have everything in them")
	}
	if !regexp.MustCompile(`^[0-9A-F]{16}$`).MatchString(*install) {
		return errors.New("give the installation's code: the 16 letters and numbers under Settings, Plan")
	}
	seed, err := base64.StdEncoding.DecodeString(os.Getenv("VOWTRO_LICENCE_PRIVATE_KEY"))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("VOWTRO_LICENCE_PRIVATE_KEY must hold the private key from new-pair")
	}
	key, err := licence.Sign(ed25519.NewKeyFromSeed(seed),
		licence.Licence{Company: *company, Install: *install, Plan: *plan, TeamTools: *tools, ExtraSites: *sites, Expires: time.Now().AddDate(0, 0, *days).UTC().Truncate(time.Second)})
	if err != nil {
		return err
	}
	fmt.Println(key)
	return nil
}
