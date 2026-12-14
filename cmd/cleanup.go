/*
Copyright © 2023 Massimo Triassi <contact@triassi.ca>
*/
package cmd

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/m-triassi/wowforge-cli/internal/files"
	"github.com/m-triassi/wowforge-cli/internal/ui"
	"github.com/spf13/cobra"
)

var cleanupCmd = &cobra.Command{
	Use:   "cleanup",
	Short: "Delete leftover downloads",
	Long: `Deletes everything in the download folder, <download-dir>/wowforge-cli (the system temp
folder when download-dir is not set), and prints the space freed. Zips are normally deleted
after installing, so this only finds downloads left by an interrupted or failed run.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		p := ui.New(cmd.OutOrStdout(), cmd.ErrOrStderr())
		dir := newClient().DownloadPath
		// Never delete outside a folder this tool created.
		if filepath.Base(dir) != "wowforge-cli" {
			return fmt.Errorf("refusing to clean %s: it is not a wowforge-cli download folder", dir)
		}

		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) || (err == nil && len(entries) == 0) {
			p.Line("Nothing to clean up in %s.", dir)
			return nil
		}
		if err != nil {
			return fmt.Errorf("could not read %s: %w", dir, err)
		}

		var freed int64
		for _, e := range entries {
			path := filepath.Join(dir, e.Name())
			size := pathSize(path)
			if err := filesystem.Delete(path); err != nil {
				return err
			}
			p.Line("Removing: %s... (%s)", path, ui.Size(size))
			freed += size
		}
		p.Line("This operation freed approximately %s of disk space.", ui.Size(freed))
		return nil
	},
}

// pathSize is the total size of the regular files at or under path.
func pathSize(path string) int64 {
	var total int64
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

func init() {
	rootCmd.AddCommand(cleanupCmd)
}
