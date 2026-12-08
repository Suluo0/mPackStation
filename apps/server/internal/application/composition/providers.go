package composition

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"

	"mpackstation/internal/config"
	"mpackstation/internal/provider"
	"mpackstation/internal/store"
)

// providerRegistry assembles the configured external adapters for this process.
func providerRegistry(db *sql.DB, metadataQPS int) (*provider.Registry, error) {
	// The stored key is sealed; install the process box before any repository
	// reads it (B-13).
	installSecretBox()
	key, err := configuredCurseForgeKey(db)
	if err != nil {
		return nil, err
	}
	return buildProviderRegistry("https://api.modrinth.com", "https://api.curseforge.com", os.Getenv("MODRINTH_TOKEN"), key, metadataQPS)
}

func buildProviderRegistry(modrinthBase, curseForgeBase, modrinthToken, curseForgeKey string, metadataQPS int) (*provider.Registry, error) {
	adapters := []provider.Adapter{}
	mr, err := provider.NewHTTPAdapterWithPolicies(provider.Modrinth, modrinthBase, modrinthToken, nil,
		provider.URLPolicy{AllowedHosts: []string{"api.modrinth.com"}}, provider.URLPolicy{})
	if err != nil {
		return nil, fmt.Errorf("configure Modrinth provider: %w", err)
	}
	adapters = append(adapters, mr)
	if curseForgeKey != "" {
		if cf, err := provider.NewHTTPAdapterWithPolicies(provider.CurseForge, curseForgeBase, curseForgeKey, nil,
			provider.URLPolicy{AllowedHosts: []string{"api.curseforge.com"}}, provider.URLPolicy{}); err != nil {
			return nil, fmt.Errorf("configure CurseForge provider: %w", err)
		} else {
			adapters = append(adapters, cf)
		}
	}
	return provider.NewRegistryWithMetadataQPS(metadataQPS, adapters...), nil
}

func configuredCurseForgeKey(db *sql.DB) (string, error) {
	key := os.Getenv("CURSEFORGE_API_KEY")
	if key == "" {
		if secrets, ferr := config.LoadSecretsFile(config.SecretsPath()); ferr == nil {
			key = secrets["curseforge_api_key"]
		}
	}
	if key == "" && db != nil {
		if saved, err := store.NewRepository(db).GetSecret(context.Background(), "curseforge_api_key"); err == nil {
			key = saved
			if fileSecrets, ferr := config.LoadSecretsFile(config.SecretsPath()); ferr == nil && fileSecrets["curseforge_api_key"] == "" {
				if serr := config.SaveSecretsFile(config.SecretsPath(), map[string]string{"curseforge_api_key": saved}); serr != nil {
					log.Printf("migrate curseforge key to secrets file: %v", serr)
				}
			}
		} else if !errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("load configured CurseForge key: %w", err)
		}
	}
	return key, nil
}
