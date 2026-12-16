package ai

import (
	"context"
	"log/slog"
	"testing"
)

type panicProvider struct {
	stub
}

func (panicProvider) Generate(context.Context, Request) (*WizardPack, error) {
	panic("boom on model output")
}

// TestWizardPanicRecoversAndFreesSlot (J12, PA-2): a panic inside the AI
// wizard background goroutine is recovered by safego, ends the run in state
// error, and releases the AI slot.
func TestWizardPanicRecoversAndFreesSlot(t *testing.T) {
	d := &Handlers{
		Wizard: &Wizard{Slots: &Slots{}},
		Log:    slog.New(slog.DiscardHandler),
	}
	release, ok := d.Wizard.Slots.Take(7)
	if !ok {
		t.Fatal("initial slot take failed")
	}
	run := d.Wizard.start("generate", 7, 0, KeyEntry{Provider: ProviderFake}, nil)
	done := d.launchWizard(run, &panicProvider{}, Request{Pasted: "sum"}, false, 7, Secret{}, release)
	<-done

	v, ok := d.Wizard.view(run.id, 7)
	if !ok {
		t.Fatal("wizard run missing after panic")
	}
	if v.State != wizardFailed || v.Error == nil || v.Error.Code != "internal" {
		t.Fatalf("wizard view = %+v, want state=%q code=%q", v, wizardFailed, "internal")
	}
	release2, ok := d.Wizard.Slots.Take(7)
	if !ok {
		t.Fatal("slot was not freed after panic")
	}
	release2()
}
