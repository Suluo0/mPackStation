package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"image/png"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mpackstation/internal/workgate"
)

func TestIconsParallelMatchesSerialBytesOrderAndMissingReasons(t *testing.T) {
	r := newIconResources()
	texture := pngBytes(t, colorForIconTest())
	for _, name := range []string{"zeta", "alpha", "missing", "middle"} {
		model := `{"parent":"item/generated","textures":{"layer0":"test:item/` + name + `"}}`
		r.models["test:item/"+name] = json.RawMessage(model)
		if name != "missing" {
			r.textures["test:item/"+name] = append([]byte(nil), texture...)
		}
	}
	modelsBefore := cloneRawMessageMapForIconTest(r.models)
	texturesBefore := cloneByteMapForIconTest(r.textures)

	keys := make([]string, 0, len(r.models))
	for key := range r.models {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	wantIcons := make([]ContentItem, 0, len(keys))
	wantMissing := map[string]string{}
	for _, key := range keys {
		id := strings.TrimPrefix(key, "test:item/")
		img, reason := r.icon(key)
		if img == nil {
			wantMissing["test:"+id] = reason
			continue
		}
		wantIcons = append(wantIcons, encodeItemIcon(img, "test:"+id, reason))
	}

	gotIcons, gotMissing, err := r.iconsContext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotIcons, wantIcons) || !reflect.DeepEqual(gotMissing, wantMissing) {
		t.Fatalf("parallel output differs from serial output\nicons: got %#v\nwant %#v\nmissing: got %#v\nwant %#v", gotIcons, wantIcons, gotMissing, wantMissing)
	}
	if !reflect.DeepEqual(r.models, modelsBefore) || !reflect.DeepEqual(r.textures, texturesBefore) {
		t.Fatal("rendering mutated shared model or texture inputs")
	}
	selected, err := r.renderInventoryIcons(context.Background(), map[string]int{"test:alpha": 0, "test:missing": 1})
	if err != nil || len(selected) != 2 || selected[0].id != "test:alpha" || selected[1].id != "test:missing" || selected[1].reason != wantMissing["test:missing"] {
		t.Fatalf("selected inventory renders: %+v, %v", selected, err)
	}
	image, _ := r.icon("test:item/alpha")
	var original bytes.Buffer
	if err := png.Encode(&original, image); err != nil || !bytes.Equal(original.Bytes(), selected[0].data) {
		t.Fatalf("pooled encoder changed published PNG bytes: %v", err)
	}
}

func TestIconRenderResultsShareGlobalLimitAndPreserveInputOrder(t *testing.T) {
	oldProcs := runtime.GOMAXPROCS(2)
	defer runtime.GOMAXPROCS(oldProcs)
	keys := []string{"first", "second", "third", "fourth"}
	var active, maximum atomic.Int32
	reachedTwo := make(chan struct{})
	var signalOnce sync.Once
	release := make(chan struct{})
	render := func(key string) iconRenderResult {
		current := active.Add(1)
		for old := maximum.Load(); current > old && !maximum.CompareAndSwap(old, current); old = maximum.Load() {
		}
		if current >= 2 {
			signalOnce.Do(func() { close(reachedTwo) })
		}
		<-release
		active.Add(-1)
		return iconRenderResult{id: key, data: []byte(key)}
	}

	results := make([][]iconRenderResult, 2)
	errs := make([]error, 2)
	var group sync.WaitGroup
	for call := range results {
		group.Add(1)
		go func(call int) {
			defer group.Done()
			results[call], errs[call] = renderIconResults(context.Background(), keys, render)
		}(call)
	}
	select {
	case <-reachedTwo:
	case <-time.After(2 * time.Second):
		close(release)
		group.Wait()
		t.Fatal("render jobs did not overlap with GOMAXPROCS=2")
	}
	close(release)
	group.Wait()
	if maximum.Load() != maxConcurrentIconRenders {
		t.Fatalf("global render concurrency = %d, want hard cap %d", maximum.Load(), maxConcurrentIconRenders)
	}
	for call := range results {
		if errs[call] != nil {
			t.Fatal(errs[call])
		}
		for i, result := range results[call] {
			if result.id != keys[i] || string(result.data) != keys[i] {
				t.Fatalf("call %d result order at %d = %#v, want key %q", call, i, result, keys[i])
			}
		}
	}
}

func TestIconRenderResultsCancelBeforeStartingWork(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var calls atomic.Int32
	_, err := renderIconResults(ctx, []string{"unstarted"}, func(string) iconRenderResult {
		calls.Add(1)
		return iconRenderResult{}
	})
	if !errors.Is(err, context.Canceled) || calls.Load() != 0 {
		t.Fatalf("cancel result err=%v render_calls=%d", err, calls.Load())
	}
}

func TestIconRenderResultsCancelStopsDispatchAndWaitsForActiveRender(t *testing.T) {
	oldProcs := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(oldProcs)
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	done := make(chan error, 1)
	go func() {
		_, err := renderIconResults(ctx, []string{"active", "must-not-start"}, func(key string) iconRenderResult {
			calls.Add(1)
			close(started)
			<-release
			return iconRenderResult{id: key}
		})
		done <- err
	}()
	<-started
	cancel()
	close(release)
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled render err=%v, want context.Canceled", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("renderer calls after cancellation = %d, want only the in-flight call", calls.Load())
	}
}

// Keep fixture helpers local to this test file to avoid exposing renderer internals.
func cloneRawMessageMapForIconTest(src map[string]json.RawMessage) map[string]json.RawMessage {
	copy := make(map[string]json.RawMessage, len(src))
	for key, value := range src {
		copy[key] = append(json.RawMessage(nil), value...)
	}
	return copy
}

func cloneByteMapForIconTest(src map[string][]byte) map[string][]byte {
	copy := make(map[string][]byte, len(src))
	for key, value := range src {
		copy[key] = append([]byte(nil), value...)
	}
	return copy
}

func colorForIconTest() color.NRGBA { return color.NRGBA{R: 175, G: 90, B: 35, A: 255} }

func TestIconRenderSmallFixtureTiming(t *testing.T) {
	r := newIconResources()
	texture := pngBytes(t, colorForIconTest())
	for i := 0; i < 16; i++ {
		name := fmt.Sprintf("item_%02d", i)
		r.models["test:item/"+name] = json.RawMessage(`{"parent":"item/generated","textures":{"layer0":"test:item/shared"}}`)
	}
	r.textures["test:item/shared"] = texture
	keys := make([]string, 0, len(r.models))
	for key := range r.models {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	start := time.Now()
	for _, key := range keys {
		img, reason := r.icon(key)
		if img == nil {
			t.Fatalf("serial fixture icon %s missing: %s", key, reason)
		}
		_ = encodeItemIcon(img, key, reason)
	}
	serial := time.Since(start)
	start = time.Now()
	icons, missing, err := r.iconsContext(context.Background())
	parallel := time.Since(start)
	if err != nil || len(icons) != len(keys) || len(missing) != 0 {
		t.Fatalf("parallel fixture: icons=%d missing=%d err=%v", len(icons), len(missing), err)
	}
	t.Logf("small 16-item synthetic fixture: serial=%s bounded_parallel=%s (behavior fixture only; not a package performance claim)", serial, parallel)
}

func TestForegroundActivityDoesNotPauseAnUnfinishedParallelIconRender(t *testing.T) {
	oldProcs := runtime.GOMAXPROCS(2)
	defer runtime.GOMAXPROCS(oldProcs)
	guard, cancelGuard := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelGuard()
	ctx, stop := workgate.WithWorkTimeout(guard, 150*time.Millisecond)
	defer stop()
	gate := workgate.New(0)
	begun, siblingFinished := make(chan struct{}), make(chan struct{})
	unblock := make(chan struct{})
	done := make(chan error, 1)
	defer func() { close(unblock); <-done }()
	go func() {
		_, err := renderIconResults(gate.Bind(ctx), []string{"blocked", "finishes", "must-not-start"}, func(key string) iconRenderResult {
			switch key {
			case "blocked":
				close(begun)
				<-unblock
			case "finishes":
				close(siblingFinished)
			default:
				t.Error("another icon began with a stalled sibling during foreground work")
			}
			return iconRenderResult{id: key}
		})
		done <- err
	}()
	select {
	case <-begun:
	case <-guard.Done():
		t.Fatal(guard.Err())
	}
	select {
	case <-siblingFinished:
	case <-guard.Done():
		t.Fatal(guard.Err())
	}
	stopSearching := gate.Begin()
	defer stopSearching()
	select {
	case <-ctx.Done():
		if ctx.Err() != context.DeadlineExceeded {
			t.Fatal(ctx.Err())
		}
	case <-time.After(time.Second):
		t.Fatal("the active decoder was exempted from the work budget")
	}
}
