package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"strings"
)

const usage = `Usage: gcloud-ddns --zone <zone> [--project <project>] [--dry-run]
                  [--ip-source <porkbun|ipify>] <domain> <name>
Use "" for the zone apex. Put flags before the domain.`

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	opts, err := parseArgs(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(stdout, usage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "Error: %s\n%s\n", err, usage)
		return 1
	}
	if err := updateDNS(ctx, opts, stdout); err != nil {
		fmt.Fprintf(stderr, "Error: %s\n", err)
		return 1
	}
	return 0
}

func updateDNS(ctx context.Context, opts options, stdout io.Writer) error {
	credentials, err := loadCloudDNSCredentials(serviceAccountKeyPath, opts.project)
	if err != nil {
		return err
	}
	publicIP, err := lookupPublicIPv4(ctx, opts.ipSource)
	if err != nil {
		return err
	}
	accessToken, err := credentials.accessToken(ctx)
	if err != nil {
		return err
	}
	client := newCloudDNSClient(credentials.project, opts.zone, accessToken)
	return updateARecordSet(ctx, client, opts, publicIP, stdout)
}

func updateARecordSet(ctx context.Context, client *cloudDNSClient, opts options, publicIP netip.Addr, stdout io.Writer) error {
	current, err := client.readARecordSet(ctx, opts.recordOwner)
	if err != nil {
		return err
	}
	name := strings.TrimSuffix(opts.recordOwner, ".")
	if current.address == publicIP {
		fmt.Fprintf(stdout, "Unchanged: %s A %s\n", name, publicIP)
		return nil
	}
	if opts.dryRun {
		fmt.Fprintf(stdout, "Dry run: would update %s A %s -> %s\n", name, current.address, publicIP)
		return nil
	}
	if err := client.replaceARecordSet(ctx, current, publicIP); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Updated: %s A %s -> %s\n", name, current.address, publicIP)
	return nil
}
