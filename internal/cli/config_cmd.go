package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/bcollard/marina/internal/config"
	"github.com/spf13/cobra"
)

func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Manage marina configuration",
	}
	cmd.AddCommand(newConfigEditCmd(), newConfigAnnotateCmd(), newConfigExplainCmd())
	return cmd
}

func newConfigAnnotateCmd() *cobra.Command {
	var print bool
	cmd := &cobra.Command{
		Use:   "annotate",
		Short: "Add the option descriptions as comments to the config file",
		Long: `Adds a comment above every key of the config file describing the option, as in
a config marina generates. Options the file leaves out are shown commented out.
Values, key order and your own comments are kept. The previous file is saved as
<config>.bak.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := os.ReadFile(configFile)
			if err != nil {
				return fmt.Errorf("reading config: %w", err)
			}
			out, err := config.Annotate(data)
			if err != nil {
				return err
			}
			if print {
				fmt.Print(out)
				return nil
			}
			if out == string(data) {
				fmt.Printf("%s already carries the comments.\n", configFile)
				return nil
			}
			info, err := os.Stat(configFile)
			if err != nil {
				return err
			}
			bak := configFile + ".bak"
			if err := os.WriteFile(bak, data, info.Mode().Perm()); err != nil {
				return fmt.Errorf("saving %s: %w", bak, err)
			}
			if err := writeFileAtomic(configFile, []byte(out), info.Mode().Perm()); err != nil {
				return err
			}
			fmt.Printf("Annotated %s (previous version: %s).\n", configFile, bak)
			return nil
		},
	}
	cmd.Flags().BoolVar(&print, "print", false, "Write the annotated config to stdout; leave the file unchanged")
	return cmd
}

func newConfigExplainCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "explain [key]",
		Short: "Describe a config option (no key: list them all)",
		Example: `  marina config explain network.dns.ingress
  marina config explain registries.mirrors[].username`,
		Args: cobra.MaximumNArgs(1),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			var keys []string
			for _, o := range config.OptionDocs() {
				keys = append(keys, o.Path)
			}
			return keys, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				fmt.Print(config.ExplainIndex())
				return nil
			}
			out, err := config.Explain(args[0])
			if err != nil {
				return err
			}
			fmt.Print(out)
			return nil
		},
	}
}

func newConfigEditCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "edit",
		Short: "Open the marina config file in $EDITOR",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runConfigEdit()
		},
	}
}

func runConfigEdit() error {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		for _, e := range []string{"nano", "vi"} {
			if _, err := exec.LookPath(e); err == nil {
				editor = e
				break
			}
		}
	}
	if editor == "" {
		return fmt.Errorf("no editor found: set $EDITOR or $VISUAL")
	}

	if _, err := os.Stat(configFile); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(configFile), 0o750); err != nil {
			return fmt.Errorf("creating config dir: %w", err)
		}
		if err := config.WriteDefaultConfig(configFile); err != nil {
			return fmt.Errorf("creating default config: %w", err)
		}
		fmt.Printf("Created default config at %s\n", configFile)
	}

	cmd := exec.Command(editor, configFile)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
