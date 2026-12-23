package main

import (
	"bytes"
	"context"
	"os"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/release"
	"github.com/Gaurav-Gosain/tuios/internal/tmlapp"
	"github.com/Gaurav-Gosain/tuios/internal/tmlpack"
	"tuios.dev/ui/cli"
)

func exportDesign(cmd *cobra.Command, name string) ([]byte, error) {
	src, err := readTMLSource(name, cmd.InOrStdin())
	if err != nil {
		return nil, err
	}
	if err := checkTMLSource(name, src, cmd.ErrOrStderr()); err != nil {
		return nil, err
	}
	return src, nil
}

func newTMLExportCommand() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "export FILE --go DIR",
		Short: "Write a Go module with the TML file inside",
		Long: `Write a Go module to a new or empty directory. Use - for standard input.
Run go build in that directory. Add your code to onClose in main.go.
A close action sends its value to that function.`,
		Example: "  tuios tml export dashboard.tml --go dashboard",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			src, err := exportDesign(cmd, args[0])
			if err != nil {
				return err
			}
			return tmlapp.Export(dir, src)
		},
	}
	cmd.Flags().StringVar(&dir, "go", "", "Write Go source to this directory")
	_ = cmd.MarkFlagRequired("go")
	return cmd
}

func newTMLBuildCommand() *cobra.Command {
	var output, goos, arch, runner string
	cmd := &cobra.Command{
		Use:   "build FILE -o NAME",
		Short: "Build a standalone terminal app from a TML file",
		Long: `Build an app without Go. Use - for standard input. The app includes the design.
This command downloads a runner from the tuios release and checks its checksum.
Use --runner with a trusted local runner to build offline.

An app from a file that you made with tml edit on this computer runs its commands.
Each other app asks you at each start, before it runs a command. Use --no-commands
to look at an app without its commands.`,
		Example: `  tuios tml build dashboard.tml -o dashboard
  tuios tml build dashboard.tml -o dashboard.exe --os windows --arch amd64`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if (goos != "linux" && goos != "darwin" && goos != "windows") || (arch != "amd64" && arch != "arm64") {
				return errfmt.Errorf("no runner for %s/%s. Choose linux, darwin or windows with amd64 or arm64", goos, arch)
			}
			src, err := exportDesign(cmd, args[0])
			if err != nil {
				return err
			}
			if in, err := os.Stat(args[0]); err == nil {
				if out, err := os.Stat(output); err == nil && os.SameFile(in, out) {
					return errfmt.Errorf("%s is the design. Choose a different output file", output)
				}
			}
			var data []byte
			if runner != "" {
				data, err = os.ReadFile(runner)
			} else {
				data, err = downloadRunner(cmd.Context(), goos, arch)
			}
			if err != nil {
				return err
			}
			program, err := tmlpack.Build(data, src, goos, arch)
			if err != nil {
				return err
			}
			if err := atomicfile.Write(output, program, 0o755, false); err != nil {
				return err
			}
			cli.Built(args[0], output, src)
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "Write the app to this file")
	_ = cmd.MarkFlagRequired("output")
	cmd.Flags().StringVar(&goos, "os", runtime.GOOS, "Choose linux, darwin or windows")
	cmd.Flags().StringVar(&arch, "arch", runtime.GOARCH, "Choose amd64 or arm64")
	cmd.Flags().StringVar(&runner, "runner", "", "Use a trusted local runner instead of a download")
	return cmd
}

func downloadRunner(ctx context.Context, goos, arch string) ([]byte, error) {
	src := releaseSource()
	var rel release.Release
	var err error
	if _, ok := release.ParseVersion(version); ok {
		rel, err = src.Tag(ctx, "v"+strings.TrimPrefix(version, "v"))
	} else {
		rel, err = src.Latest(ctx, false)
	}
	if err != nil {
		return nil, errfmt.Errorf("cannot find the runner release. Check the connection or use --runner. %w", err)
	}
	return runnerFromRelease(ctx, src, rel, goos, arch)
}

func runnerFromRelease(ctx context.Context, src release.Source, rel release.Release, goos, arch string) ([]byte, error) {
	const binary = "tml-runner"
	name, err := release.AssetName(binary, rel.Tag, goos, arch)
	if err != nil {
		return nil, err
	}
	asset, ok := rel.AssetNamed(name)
	if !ok {
		return nil, errfmt.Errorf("release %s has no %s. Use --runner with a trusted local runner", rel.Tag, name)
	}
	sums, err := fetchChecksums(ctx, src, rel)
	if err != nil {
		return nil, err
	}
	data, err := readAsset(ctx, src, asset)
	if err != nil {
		return nil, err
	}
	if err := sums.Verify(name, data); err != nil {
		return nil, err
	}
	exe := binary
	if goos == "windows" {
		exe += ".exe"
	}
	return release.BinaryFromArchive(bytes.NewReader(data), exe)
}
