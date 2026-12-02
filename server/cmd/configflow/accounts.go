package main

import (
	"context"
	"path/filepath"

	"configflow/internal/auth"
	"configflow/internal/authstore"
	"configflow/internal/store"
)

// usePanelAccounts opens the panel account table of the data directory's
// database, enables the stored account (when the environment sets none) and
// keeps the token signing key across restarts unless JWT_SECRET_KEY is set.
func usePanelAccounts(ctx context.Context, dataDir string, config auth.Config) (*authstore.Store, error) {
	accounts, err := authstore.Open(filepath.Join(dataDir, store.Filename))
	if err != nil {
		return nil, err
	}
	if err := auth.UsePanelAccounts(ctx, accounts); err != nil {
		accounts.Close()
		return nil, err
	}
	if config.UnsafeSecretReason != "" {
		key, err := accounts.SigningKey(ctx)
		if err != nil {
			config.TemporarySecretWarning()
			return accounts, nil
		}
		auth.SetSecret(key)
	}
	return accounts, nil
}
