package app

import (
	"context"
	"errors"
	"log/slog"
	"os"

	"github.com/capikit/capibox/internal/config"
	"github.com/capikit/capibox/internal/crypto"
	"github.com/capikit/capibox/internal/store"
)

// OpenVault builds the secret vault from the master key and checks that the
// key is the one of this database.
func OpenVault(ctx context.Context, cfg *config.Config, st *store.Store, log *slog.Logger) (*crypto.Vault, error) {
	master, err := crypto.MasterKeyFromEnv()
	if errors.Is(err, crypto.ErrNoMasterKey) && cfg.MasterKeyFile != "" {
		master, err = crypto.ParseKey("", cfg.MasterKeyFile, "--master-key-file")
	}
	if err != nil {
		return nil, err
	}
	// The processes capibox starts must never inherit the key.
	_ = os.Unsetenv(crypto.EnvMasterKey)
	_ = os.Unsetenv(crypto.EnvMasterKeyFile)
	vault, err := crypto.NewVault(master, st)
	if err != nil {
		return nil, err
	}
	if k, err := st.AnyDataKey(ctx); err != nil {
		return nil, err
	} else if k != nil {
		if err := vault.Check(k); err != nil {
			return nil, err
		}
	}
	return vault, nil
}
