package hub

import (
	"context"
	"time"

	"github.com/TRusselo/nvbars/internal/events"
	"github.com/TRusselo/nvbars/internal/ollama"
)

// Automatic reload of models that spilled into RAM.
//
// A model that did not fit when it loaded stays partly on the CPU even after
// the card has room again. When enabled (and workload actions are allowed),
// nvbars unloads such a model and loads it again once the room has been there
// for a while and the card is idle, so a request is unlikely to be cut off.
// It is cautious: one reload per model per cooldown, and no second attempt
// unless the card has gained room since the last one.
var (
	autoSettle          = 45 * time.Second // the room must last this long
	autoCooldown        = 10 * time.Minute // between reloads of one model
	autoIdleMax         = 10               // card compute use (%) must be below this
	autoHeadroom uint64 = 256 << 20        // free memory wanted beyond what the model needs
	autoMinGain  uint64 = 256 << 20        // after a failed reload, wait for this much more room
)

type autoState struct {
	since   time.Time // when the room was first seen
	last    time.Time // last reload attempt
	freeAt  uint64    // free memory at that attempt
	running bool
}

// enableAuto sets whether workload actions are allowed at all, and where to
// report what was done.
func (h *Hub) enableAuto(allowed bool, audit func(instance, model, result string)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.autoAllowed, h.autoAudit = allowed, audit
}

// autoReload looks at the spills found by the last poll and reloads at most
// the ones that are ready. It never blocks the poll. Callers hold h.mu.
func (h *Hub) autoReload(now time.Time, spills []spillAt) {
	if !h.prefs.Get().AutoReload {
		return
	}
	if !h.autoAllowed {
		return
	}
	live := map[string]bool{}
	for _, sp := range spills {
		key := sp.Instance + "\x00" + sp.Model
		live[key] = true
		st := h.auto[key]
		if st == nil {
			st = &autoState{}
			h.auto[key] = st
		}
		ready := sp.Fits && sp.Free >= sp.Bytes+autoHeadroom && sp.CardUtil < autoIdleMax
		if !ready {
			st.since = time.Time{}
			continue
		}
		if st.since.IsZero() {
			st.since = now
		}
		switch {
		case st.running, now.Sub(st.since) < autoSettle:
			continue
		case !st.last.IsZero() && now.Sub(st.last) < autoCooldown:
			continue
		case !st.last.IsZero() && sp.Free < st.freeAt+autoMinGain:
			continue // tried before and it did not help: wait for more room
		}
		cfg, ok := h.instanceLocked(sp.Instance)
		if !ok {
			continue
		}
		st.running, st.last, st.freeAt = true, now, sp.Free
		go h.reloadOne(cfg, sp, st)
	}
	for k := range h.auto {
		if !live[k] && !h.auto[k].running && time.Since(h.auto[k].last) > autoCooldown {
			delete(h.auto, k)
		}
	}
}

func (h *Hub) reloadOne(cfg InstanceConfig, sp spillAt, st *autoState) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	c := ollama.New(cfg.URL)
	// Keep a "stay loaded" setting: Ollama reports it as an expiry far in the future.
	var keep any
	if time.Until(sp.Expires) > 365*24*time.Hour {
		keep = -1
	}
	h.noteAction(cfg.Name, sp.Model, "auto-unload")
	err := c.Unload(ctx, sp.Model)
	if err == nil {
		h.noteAction(cfg.Name, sp.Model, "auto-load")
		if keep != nil {
			err = c.LoadKeeping(ctx, sp.Model, keep)
		} else {
			err = c.Load(ctx, sp.Model)
		}
	}
	result := "ok"
	if err != nil {
		result = "error: " + err.Error()
	}
	h.mu.Lock()
	st.running = false
	audit := h.autoAudit
	h.mu.Unlock()
	if audit != nil {
		audit(cfg.Name, sp.Model, result)
	}
	if err != nil {
		h.events.Add(events.Event{Kind: events.ReloadFail, Instance: cfg.Name, Model: sp.Model, Certain: true, Reason: "automatic reload failed", Detail: err.Error()})
	}
}
