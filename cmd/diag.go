package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/DOME-Marketplace/tmfgo/config"
	"github.com/DOME-Marketplace/tmfgo/internal/errl"
	_ "github.com/DOME-Marketplace/tmfgo/migrations"
	repository "github.com/DOME-Marketplace/tmfgo/tmfserver/repository"
	service "github.com/DOME-Marketplace/tmfgo/tmfserver/service"
	"github.com/spf13/cobra"
)

var (
	diagDumpAll         bool
	diagDumpPublic      bool
	diagDumpPrivate     bool
	diagDisplayResource string
	diagDisplayAll      bool
)

var diagCmd = &cobra.Command{
	Use:   "diag",
	Short: "Run diagnostics on a remote TMF server",
	Long:  `Provides diagnostic tools for inspecting and analyzing data from a remote TM Forum API server.`,
}

var diagDumpCmd = &cobra.Command{
	Use:   "dump",
	Short: "Download objects from a remote TMF server into a diagnostic SQLite database",
	Long: `Downloads TMF objects from the configured remoteTMFServer into a dedicated
diagnostic SQLite database (data/diag.<domain>.db) using the same schema as tmfgo.`,
	RunE: func(c *cobra.Command, args []string) error {
		configuration, err := config.LoadConfig(environment, debugFlag)
		if err != nil {
			return errl.Errorf("failed to load configuration: %w", err)
		}

		diagDBPath, err := service.DiagDBPath(configuration)
		if err != nil {
			return errl.Errorf("failed to compute diagnostic database path: %w", err)
		}

		if err := os.MkdirAll(filepath.Dir(diagDBPath), 0o755); err != nil {
			return errl.Errorf("failed to create diagnostic database directory: %w", err)
		}

		dbService, err := repository.NewDBService(diagDBPath, configuration.ServerOperatorOrganizationIdentifier)
		if err != nil {
			return errl.Errorf("failed to open diagnostic database: %w", err)
		}
		defer func() {
			_ = dbService.Close()
		}()

		tmfClient, err := service.NewClient(&service.TMFClientConfig{
			BaseURL:      configuration.RemoteTMFServer,
			Timeout:      120,
			InternalMode: configuration.Features.InsideKubeCluster,
		})
		if err != nil {
			return errl.Errorf("failed to create TMF client: %w", err)
		}

		scope := service.DumpAll
		switch {
		case diagDumpPublic:
			scope = service.DumpPublic
		case diagDumpPrivate:
			scope = service.DumpPrivate
		}

		summary, err := service.DumpRemoteServer(c.Context(), tmfClient, dbService, service.DumpOptions{
			Scope: scope,
		})
		if err != nil {
			return errl.Errorf("diagnostic dump failed: %w", err)
		}
		summary.DBPath = diagDBPath
		summary.RemoteServer = configuration.RemoteTMFServer.String()

		fmt.Print(summary.FormatTable())
		return nil
	},
}

var diagDisplayCmd = &cobra.Command{
	Use:   "display",
	Short: "Display validation messages stored in the local diagnostic database",
	Long: `Queries only the local diagnostic SQLite database (data/diag.<domain>.db) populated
by 'tmfgo diag dump' and prints the stored _validation messages for each object
without contacting the remote server.`,
	RunE: func(c *cobra.Command, args []string) error {
		configuration, err := config.LoadConfig(environment, debugFlag)
		if err != nil {
			return errl.Errorf("failed to load configuration: %w", err)
		}

		diagDBPath, err := service.DiagDBPath(configuration)
		if err != nil {
			return errl.Errorf("failed to compute diagnostic database path: %w", err)
		}

		if _, err := os.Stat(diagDBPath); err != nil {
			if os.IsNotExist(err) {
				return errl.Errorf("diagnostic database %s does not exist; run 'tmfgo diag dump' first", diagDBPath)
			}
			return errl.Errorf("failed to access diagnostic database %s: %w", diagDBPath, err)
		}

		dbService, err := repository.NewDBService(diagDBPath, configuration.ServerOperatorOrganizationIdentifier)
		if err != nil {
			return errl.Errorf("failed to open diagnostic database: %w", err)
		}
		defer func() {
			_ = dbService.Close()
		}()

		report, err := service.DisplayDiagValidations(dbService, service.DisplayOptions{
			Resource: diagDisplayResource,
			ShowAll:  diagDisplayAll,
		})
		if err != nil {
			return errl.Errorf("failed to display diagnostic validations: %w", err)
		}
		report.DBPath = diagDBPath

		fmt.Print(report.Format())
		return nil
	},
}

func init() {
	diagDumpCmd.Flags().BoolVar(&diagDumpAll, "all", false, "Download both public and private resources")
	diagDumpCmd.Flags().BoolVar(&diagDumpPublic, "public", false, "Download only public resources")
	diagDumpCmd.Flags().BoolVar(&diagDumpPrivate, "private", false, "Download only private resources")
	diagDumpCmd.MarkFlagsMutuallyExclusive("all", "public", "private")
	diagDumpCmd.MarkFlagsOneRequired("all", "public", "private")

	diagDisplayCmd.Flags().StringVar(&diagDisplayResource, "resource", "", "Filter output to a single TMF resource type")
	diagDisplayCmd.Flags().BoolVar(&diagDisplayAll, "all", false, "Include valid objects that have no validation messages")

	diagCmd.AddCommand(diagDumpCmd)
	diagCmd.AddCommand(diagDisplayCmd)
	rootCmd.AddCommand(diagCmd)
}
