// Command metadata prints build and release values from target metadata.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alecthomas/kong"

	"github.com/ririnto/static-builds/internal/metadata"
)

func run(args []string) error {
	var cli struct {
		Command  string  `arg:"" enum:"get-env,get-official-version,get-tag-prefix,get-target-from-tag,get-release-files,get-downloads,verify-release" help:"Metadata query to execute."`
		Argument string  `arg:"" help:"Target name, or release tag for get-target-from-tag."`
		Archive  *string `arg:"" optional:"" help:"Local release archive for verify-release only."`
	}
	parser, err := kong.New(&cli, kong.Name("metadata"))
	if err != nil {
		return err
	}
	if _, err := parser.Parse(args); err != nil {
		return err
	}
	if cli.Command != "verify-release" && cli.Archive != nil {
		return fmt.Errorf("unexpected archive argument for %s", cli.Command)
	}
	data, err := metadata.LoadDefault()
	if err != nil {
		return err
	}
	if cli.Command == "get-target-from-tag" {
		target, err := data.TargetFromTag(cli.Argument)
		if err != nil {
			return err
		}
		_, err = fmt.Println(target.Name)
		return err
	}
	target, err := data.Target(cli.Argument)
	if err != nil {
		return err
	}
	switch cli.Command {
	case "verify-release":
		if cli.Archive == nil || *cli.Archive == "" {
			return fmt.Errorf("usage: metadata verify-release <target> <archive>")
		}
		archive := *cli.Archive
		name, ok := strings.CutSuffix(filepath.Base(archive), ".tgz")
		tag, matches := strings.CutPrefix(name, target.Name+"-")
		if !ok {
			return fmt.Errorf("expected archive %s-<tag>.tgz or <version>.tgz, got %q", target.Name, archive)
		}
		if !matches || tag == "" {
			version, err := target.OfficialVersion()
			if err != nil || name != version {
				return fmt.Errorf("expected archive %s-<tag>.tgz or <version>.tgz, got %q", target.Name, archive)
			}
		}
		for i := range data.Targets {
			other := &data.Targets[i]
			if other == target {
				continue
			}
			if other.Name == target.Name {
				return fmt.Errorf("ambiguous target %q in metadata", target.Name)
			}
			if len(other.Name) > len(target.Name) && strings.HasPrefix(name, other.Name+"-") {
				return fmt.Errorf("archive %q belongs to target %q, not %q", archive, other.Name, target.Name)
			}
		}
		files, err := target.Files()
		if err != nil {
			return err
		}
		if err := verifyArchive(archive, files); err != nil {
			return err
		}
		_, err = fmt.Println("verified", archive)
		return err
	case "get-env":
		entries, err := target.Environment()
		if err != nil {
			return err
		}
		for entry := range slices.Values(entries) {
			if _, err := fmt.Printf("%s=%s\n", entry.Key, entry.Value); err != nil {
				return err
			}
		}
	case "get-official-version":
		version, err := target.OfficialVersion()
		if err != nil {
			return err
		}
		_, err = fmt.Println(version)
		return err
	case "get-tag-prefix":
		prefix, err := target.Prefix()
		if err != nil {
			return err
		}
		_, err = fmt.Println(prefix)
		return err
	case "get-release-files":
		files, err := target.Files()
		if err != nil {
			return err
		}
		for file := range slices.Values(files) {
			if _, err := fmt.Println(file); err != nil {
				return err
			}
		}
	case "get-downloads":
		downloads, err := target.RenderDownloads()
		if err != nil {
			return err
		}
		for download := range slices.Values(downloads) {
			if _, err := fmt.Printf("%s\t%s\n", download.URL, download.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}
