package main

import (
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/input"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/tape"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

func runTapeInteractive(tapeFile string) error {
	script, err := tape.LoadFile(tapeFile)
	if err != nil {
		return errfmt.Errorf("failed to read tape file: %w", err)
	}
	if len(script.Errors) > 0 {
		fmt.Fprintf(os.Stderr, "Tape parsing errors:\n")
		for _, err := range script.Errors {
			fmt.Fprintf(os.Stderr, "  %s: %s\n", tapeFile, err)
		}
		return errfmt.Errorf("the tape file has errors, listed above. Fix them, then run it again")
	}
	commands := script.Commands

	fmt.Printf("Preparing tape script: %s\n", tapeFile)
	fmt.Printf("Total commands: %d\n", len(commands))
	fmt.Println("Press Ctrl+C to cancel, Ctrl+P to pause/resume playback")
	fmt.Println("\nStarting tuios with tape playback...")

	userConfig, err := config.LoadUserConfig()
	if err != nil {
		log.Printf("Warning: Failed to load config, using defaults: %v", err)
		userConfig = config.DefaultConfig()
	}

	settings := config.Resolve(userConfig, config.Overrides{})

	if err := theme.Initialize(interfaceFlags.ThemeName); err != nil {
		log.Printf("Warning: Failed to load theme '%s': %v", interfaceFlags.ThemeName, err)
	}

	app.SetInputHandler(input.HandleInput)

	keybindRegistry := config.NewKeybindRegistry(userConfig)

	settings.Motion = config.MotionNone

	player := tape.NewPlayer(commands)

	initialOS := app.NewOS(app.OSOptions{
		Client:          app.ClientLocal,
		KeybindRegistry: keybindRegistry,
		UserConfig:      userConfig,
		Settings:        &settings,
		ShowKeys:        interfaceFlags.ShowKeys,
	})
	initialOS.ScriptMode = true
	initialOS.ScriptPlayer = player
	initialOS.ScriptPaused = false
	initialOS.ScriptExecutor = tape.NewCommandExecutor(initialOS)

	p := tea.NewProgram(initialOS, app.ProgramOptions()...)
	initialOS.BindProgram(p)

	runReturned, finish := armSignalQuit(p)

	finalModel, err := p.Run()
	runReturned()

	failure := ""
	if finalOS, ok := finalModel.(*app.OS); ok {
		failure = finalOS.ScriptFailure
		finalOS.Cleanup()
		_, _ = os.Stdout.WriteString(finalOS.HostProgramStatusClear())
		_, _ = os.Stdout.WriteString(finalOS.DnDHostClear())
	}

	terminal.ResetTerminal()
	finish()

	if err != nil {
		return errfmt.Errorf("program error: %w", err)
	}
	if failure != "" {
		return errfmt.Errorf("the tape stopped at %s: %s", tapeFile, failure)
	}

	return nil
}

func validateTapeFile(tapeFile string) error {
	script, err := tape.LoadFile(tapeFile)
	if err != nil {
		return errfmt.Errorf("failed to read tape file: %w", err)
	}

	commands, parseErrors := script.Commands, script.Errors
	if len(parseErrors) > 0 {
		fmt.Fprintf(os.Stderr, "Parsing errors found:\n")
		for _, err := range parseErrors {
			fmt.Fprintf(os.Stderr, "  ✗ %s: %s\n", tapeFile, err)
		}
		return errfmt.Errorf("the tape file has errors, listed above. Fix them, then validate it again")
	}

	fmt.Printf("%s %s\n", cliColor("10", "✓"), cliColor("10", "Tape file is valid"))

	fmt.Printf("  %s: %s\n", cliColor("8", "File"), cliColor("7", tapeFile))
	fmt.Printf("  %s: %s\n", cliColor("8", "Commands"), cliColor("7", fmt.Sprintf("%d", len(commands))))

	if len(commands) > 0 {
		fmt.Print("\n  ")
		fmt.Print(cliBold("4", "Command Summary:"))
		fmt.Println()

		for i, cmd := range commands {
			parts := strings.Split(cmd.String(), " ")
			if len(parts) > 1 {
				cmdName := parts[0]
				args := strings.Join(parts[1:], " ")
				fmt.Printf("    %s %s %s\n",
					cliColor("6", fmt.Sprintf("[%d]", i+1)),
					cliBold("3", cmdName),
					cliColor("7", args))
			} else {
				fmt.Printf("    %s %s\n",
					cliColor("6", fmt.Sprintf("[%d]", i+1)),
					cliBold("3", parts[0]))
			}
		}
	}

	return nil
}

func listTapeFiles(asJSON bool) error {
	files, err := app.LoadTapeFiles()
	if err != nil {
		return errfmt.Errorf("failed to load tape files: %w", err)
	}

	tapeDir, _ := app.GetTapeDirectory()
	if asJSON {
		type tapeRow struct {
			Name     string    `json:"name"`
			Path     string    `json:"path"`
			Size     int64     `json:"size"`
			Modified time.Time `json:"modified"`
		}
		rows := make([]tapeRow, 0, len(files))
		for _, f := range files {
			rows = append(rows, tapeRow{Name: f.Name, Path: f.Path, Size: f.Size, Modified: f.Modified})
		}
		return printJSON(map[string]any{"dir": tapeDir, "tapes": rows})
	}

	fmt.Printf("%s\n", cliBold("4", "Tape Recordings"))
	fmt.Printf("%s\n\n", cliColor("8", "Location: "+tapeDir))

	if len(files) == 0 {
		fmt.Printf("%s\n", cliColor("8", "No tape recordings found"))
		fmt.Printf("%s\n", cliColor("8", "Use Ctrl+B, T, r in tuios to start recording"))
		return nil
	}

	for _, file := range files {
		sizeStr := units.Bytes(file.Size)
		dateStr := file.Modified.Format("2006-01-02 15:04")
		fmt.Printf("  %s  %s  %s\n",
			cliColor("3", fmt.Sprintf("%-30s", file.Name)),
			cliColor("6", fmt.Sprintf("%8s", sizeStr)),
			cliColor("8", dateStr))
	}

	fmt.Printf("\n%s found\n", plural.Count(len(files), "tape"))
	return nil
}

func showTapeDirectory() error {
	tapeDir, err := app.GetTapeDirectory()
	if err != nil {
		return errfmt.Errorf("failed to get tape directory: %w", err)
	}
	fmt.Println(tapeDir)
	return nil
}

func deleteTapeFile(name string) error {
	files, err := app.LoadTapeFiles()
	if err != nil {
		return errfmt.Errorf("failed to load tape files: %w", err)
	}

	var targetFile *app.TapeFile
	for i := range files {
		if files[i].Name == name || files[i].Name == strings.TrimSuffix(name, ".tape") {
			targetFile = &files[i]
			break
		}
	}

	if targetFile == nil {
		return errfmt.Errorf("no tape file named %q. Run 'tuios tape list' to see the tape files", name)
	}

	fmt.Printf("Delete '%s'? (yes/no): ", targetFile.Name)
	var response string
	_, _ = fmt.Scanln(&response)
	response = strings.ToLower(strings.TrimSpace(response))

	if response != "yes" && response != "y" {
		fmt.Println("Deletion cancelled.")
		return nil
	}

	if err := app.DeleteTapeFile(targetFile.Path); err != nil {
		return errfmt.Errorf("failed to delete tape file: %w", err)
	}

	fmt.Printf("%s\n", cliColor("10", "Deleted: "+targetFile.Name))
	return nil
}

func showTapeFile(name string) error {
	files, err := app.LoadTapeFiles()
	if err != nil {
		return errfmt.Errorf("failed to load tape files: %w", err)
	}

	var targetFile *app.TapeFile
	for i := range files {
		if files[i].Name == name || files[i].Name == strings.TrimSuffix(name, ".tape") {
			targetFile = &files[i]
			break
		}
	}

	if targetFile == nil {
		return errfmt.Errorf("no tape file named %q. Run 'tuios tape list' to see the tape files", name)
	}

	content, err := os.ReadFile(targetFile.Path)
	if err != nil {
		return errfmt.Errorf("failed to read tape file: %w", err)
	}

	fmt.Printf("%s\n", cliBold("4", targetFile.Name+".tape"))
	fmt.Printf("%s\n\n", cliColor("8", targetFile.Path))

	fmt.Print(string(content))

	return nil
}
