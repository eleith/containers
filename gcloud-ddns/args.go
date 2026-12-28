package main

import (
	"errors"
	"flag"
	"io"
	"regexp"
	"strings"
)

const (
	porkbunSource = "porkbun"
	ipifySource   = "ipify"

	hostnameLabelPattern = `[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?`
	maxHostnameLength    = 253
)

var (
	hostnamePattern        = regexp.MustCompile(`^` + hostnameLabelPattern + `(\.` + hostnameLabelPattern + `)*$`)
	cloudIdentifierPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.:-]*$`)
)

type options struct {
	project     string
	zone        string
	recordOwner string
	ipSource    string
	dryRun      bool
}

func parseArgs(args []string) (options, error) {
	opts := options{ipSource: porkbunSource}
	flags := newOptionFlags(&opts)
	if err := flags.Parse(args); err != nil {
		return options{}, err
	}
	if opts.zone == "" {
		return options{}, errors.New("--zone is required")
	}
	if flags.NArg() != 2 {
		return options{}, errors.New(`expected <domain> <name> (use "" for the apex); put flags before the domain`)
	}

	owner, err := absoluteRecordOwner(flags.Arg(0), flags.Arg(1))
	if err != nil {
		return options{}, err
	}
	opts.recordOwner = owner
	return opts, nil
}

func newOptionFlags(opts *options) *flag.FlagSet {
	flags := flag.NewFlagSet("gcloud-ddns", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Func("project", "override the project ID from the service-account key", opts.setProject)
	flags.Func("zone", "Cloud DNS managed zone name or ID (required)", opts.setZone)
	flags.Func("ip-source", "public IPv4 source: porkbun (default) or ipify", opts.setIPSource)
	flags.BoolFunc("dry-run", "report changes without writing DNS", opts.setDryRun)
	return flags
}

func (opts *options) setProject(id string) error {
	if !cloudIdentifierPattern.MatchString(id) {
		return errors.New("expected a project ID")
	}
	opts.project = id
	return nil
}

func (opts *options) setZone(id string) error {
	if !cloudIdentifierPattern.MatchString(id) {
		return errors.New("expected a managed zone name or ID")
	}
	opts.zone = id
	return nil
}

func (opts *options) setIPSource(source string) error {
	if source != porkbunSource && source != ipifySource {
		return errors.New("expected porkbun or ipify")
	}
	opts.ipSource = source
	return nil
}

func (opts *options) setDryRun(value string) error {
	if value != "true" {
		return errors.New("omit --dry-run to apply the update")
	}
	opts.dryRun = true
	return nil
}

func absoluteRecordOwner(domain, relativeName string) (string, error) {
	if !validHostname(domain) {
		return "", errors.New("invalid domain; use a DNS name without a trailing dot")
	}
	owner := domain
	if relativeName != "" {
		if !validHostname(relativeName) {
			return "", errors.New("invalid record name; use a relative DNS name")
		}
		owner = relativeName + "." + domain
	}
	if len(owner) > maxHostnameLength {
		return "", errors.New("the full record name is too long")
	}
	return strings.ToLower(owner) + ".", nil
}

func validHostname(name string) bool {
	return len(name) <= maxHostnameLength && hostnamePattern.MatchString(name)
}
