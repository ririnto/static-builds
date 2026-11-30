// Command metadata prints build and release values from target metadata.
package main

import (
	"fmt"
	"os"
	"slices"

	"github.com/alecthomas/kong"

	"github.com/ririnto/static-builds/internal/metadata"
)

func run(args []string) error {
	var cli struct {
		Command  string `arg:"" enum:"get-env,get-official-version,get-tag-prefix,get-target-from-tag,get-release-files,get-downloads" help:"Metadata query to execute."`
		Argument string `arg:"" help:"Target name, or release tag for get-target-from-tag."`
	}
	parser, err := kong.New(&cli, kong.Name("metadata"))
	if err != nil {
		return err
	}
	if _, err := parser.Parse(args); err != nil {
		return err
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
