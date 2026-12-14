package commands

import (
	"context"
	"errors"
	"flag"

	"app/handlers/readiness"
	"app/models"
	"go.laravel.com/console"
	"go.laravel.com/model"
)

// This records a historical owner statement. It never contacts a provider.
type RetirementHistory struct {
	server  int64
	confirm string
}

func (*RetirementHistory) Name() string { return "server:record-forge-retirement" }
func (*RetirementHistory) Description() string {
	return "Record owner-confirmed Forge retirement and cancellation locally."
}
func (a *RetirementHistory) Flags(f *flag.FlagSet) {
	f.Int64Var(&a.server, "server", 0, "Saved server ID")
	f.StringVar(&a.confirm, "confirm", "", "Exact server name")
}
func (a *RetirementHistory) Run(ctx context.Context, c *console.Console) error {
	s, err := model.Find[models.Server](ctx, a.server)
	if err != nil {
		return err
	}
	if a.confirm == "" || a.confirm != s.Name {
		return errors.New("confirm the exact server name")
	}
	if err = readiness.RecordRetirement(ctx, s); err != nil {
		return err
	}
	c.Line("Recorded owner confirmation in server history. No remote changes.")
	return nil
}
