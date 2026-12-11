package realtime

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/brynnb/new-yokosuka-server/internal/protocol"
)

// PhysicsWorkerState is a single 20 Hz authoritative simulation snapshot
// emitted by the Node deterministic Rapier 3D worker.
type PhysicsWorkerState struct {
	Event     string                                    `json:"event"`
	Version   string                                    `json:"version,omitempty"`
	WorldID   string                                    `json:"worldId,omitempty"`
	Tick      int                                       `json:"tick,omitempty"`
	Forklifts []protocol.LightyearForkliftBody          `json:"forklifts,omitempty"`
	Crates    []protocol.LightyearCrateBody             `json:"crates,omitempty"`
	Inputs    map[string]protocol.LightyearInputPayload `json:"inputs,omitempty"`
}

type workerForkliftSpec struct {
	ID               string  `json:"id"`
	DriverID         string  `json:"driverId,omitempty"`
	X                float64 `json:"x"`
	Y                float64 `json:"y"`
	Z                float64 `json:"z"`
	Yaw              float64 `json:"yaw"`
	QX               float64 `json:"qx"`
	QY               float64 `json:"qy"`
	QZ               float64 `json:"qz"`
	QW               float64 `json:"qw"`
	Lift             float64 `json:"lift"`
	Steering         float64 `json:"steering"`
	WheelRoll        float64 `json:"wheelRoll"`
	VelocityX        float64 `json:"velocityX"`
	VelocityY        float64 `json:"velocityY"`
	VelocityZ        float64 `json:"velocityZ"`
	AngularVelocityX float64 `json:"angularVelocityX"`
	AngularVelocityY float64 `json:"angularVelocityY"`
	AngularVelocityZ float64 `json:"angularVelocityZ"`
}

type workerCrateSpec struct {
	ID               string  `json:"id"`
	Style            string  `json:"style,omitempty"`
	X                float64 `json:"x"`
	Y                float64 `json:"y"`
	Z                float64 `json:"z"`
	QX               float64 `json:"qx"`
	QY               float64 `json:"qy"`
	QZ               float64 `json:"qz"`
	QW               float64 `json:"qw"`
	VelocityX        float64 `json:"velocityX"`
	VelocityY        float64 `json:"velocityY"`
	VelocityZ        float64 `json:"velocityZ"`
	AngularVelocityX float64 `json:"angularVelocityX"`
	AngularVelocityY float64 `json:"angularVelocityY"`
	AngularVelocityZ float64 `json:"angularVelocityZ"`
}

func forkliftSpecFromProtocol(fl protocol.ForkliftState) workerForkliftSpec {
	return workerForkliftSpec{
		ID:               fl.ID,
		DriverID:         fl.OwnerID,
		X:                fl.X,
		Y:                fl.Y,
		Z:                fl.Z,
		Yaw:              fl.Yaw,
		QX:               fl.QX,
		QY:               fl.QY,
		QZ:               fl.QZ,
		QW:               fl.QW,
		Lift:             fl.Lift,
		Steering:         fl.Steering,
		WheelRoll:        fl.WheelRoll,
		VelocityX:        fl.VelocityX,
		VelocityY:        fl.VelocityY,
		VelocityZ:        fl.VelocityZ,
		AngularVelocityX: fl.AngularVelocityX,
		AngularVelocityY: fl.AngularVelocityY,
		AngularVelocityZ: fl.AngularVelocityZ,
	}
}

func crateSpecFromProtocol(cr protocol.CargoState) workerCrateSpec {
	return workerCrateSpec{
		ID:               cr.ID,
		Style:            cr.Style,
		X:                cr.X,
		Y:                cr.Y,
		Z:                cr.Z,
		QX:               cr.QX,
		QY:               cr.QY,
		QZ:               cr.QZ,
		QW:               cr.QW,
		VelocityX:        cr.VelocityX,
		VelocityY:        cr.VelocityY,
		VelocityZ:        cr.VelocityZ,
		AngularVelocityX: cr.AngularVelocityX,
		AngularVelocityY: cr.AngularVelocityY,
		AngularVelocityZ: cr.AngularVelocityZ,
	}
}

// DiscoverPhysicsWorkerPath looks for `tools/physics-worker/worker.mjs`
// relative to cwd or the running binary.
func DiscoverPhysicsWorkerPath() string {
	candidates := []string{
		filepath.Join("tools", "physics-worker", "worker.mjs"),
		filepath.Join("..", "..", "tools", "physics-worker", "worker.mjs"),
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(
			candidates,
			filepath.Join(dir, "tools", "physics-worker", "worker.mjs"),
			filepath.Join(dir, "..", "tools", "physics-worker", "worker.mjs"),
		)
	}
	for _, candidate := range candidates {
		abs, err := filepath.Abs(candidate)
		if err != nil {
			continue
		}
		if info, err := os.Stat(abs); err == nil && !info.IsDir() {
			return abs
		}
	}
	return ""
}

// PhysicsWorker supervises the Node deterministic Rapier 3D sidecar process.
type PhysicsWorker struct {
	scriptPath string
	nodeBinary string
	logger     *log.Logger
	onState    func(PhysicsWorkerState)

	cmd       *exec.Cmd
	stdin     io.WriteCloser
	writeMu   sync.Mutex
	ready     atomic.Bool
	closed    atomic.Bool
	readyCh   chan struct{}
	readyOnce sync.Once
	doneCh    chan struct{}
	version   string
}

func StartPhysicsWorker(
	ctx context.Context,
	scriptPath string,
	logger *log.Logger,
	onState func(PhysicsWorkerState),
) (*PhysicsWorker, error) {
	if scriptPath == "" {
		return nil, errors.New("physics worker script path is empty")
	}
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		return nil, fmt.Errorf("node binary not found for physics worker: %w", err)
	}

	cmd := exec.CommandContext(ctx, nodeBin, scriptPath)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	w := &PhysicsWorker{
		scriptPath: scriptPath,
		nodeBinary: nodeBin,
		logger:     logger,
		onState:    onState,
		cmd:        cmd,
		stdin:      stdin,
		readyCh:    make(chan struct{}),
		doneCh:     make(chan struct{}),
	}

	go w.drainStderr(stderr)
	go w.readLoop(stdout)

	select {
	case <-w.readyCh:
		return w, nil
	case <-w.doneCh:
		return nil, errors.New("physics worker exited before reporting ready")
	case <-time.After(8 * time.Second):
		w.Close()
		return nil, errors.New("physics worker startup timed out")
	case <-ctx.Done():
		w.Close()
		return nil, ctx.Err()
	}
}

func (w *PhysicsWorker) Ready() bool {
	return w != nil && w.ready.Load() && !w.closed.Load()
}

func (w *PhysicsWorker) Version() string {
	if w == nil {
		return ""
	}
	return w.version
}

func (w *PhysicsWorker) drainStderr(r io.Reader) {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		if w.logger != nil {
			w.logger.Printf("%s", scanner.Text())
		}
	}
}

func (w *PhysicsWorker) readLoop(r io.Reader) {
	defer func() {
		w.ready.Store(false)
		_ = w.cmd.Wait()
		close(w.doneCh)
	}()
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var evt PhysicsWorkerState
		if err := json.Unmarshal(line, &evt); err != nil {
			if w.logger != nil {
				w.logger.Printf("[physics-worker] decode error: %v", err)
			}
			continue
		}
		switch evt.Event {
		case "ready":
			w.version = evt.Version
			w.ready.Store(true)
			w.readyOnce.Do(func() { close(w.readyCh) })
		case "state":
			if w.onState != nil {
				w.onState(evt)
			}
		}
	}
}

func (w *PhysicsWorker) sendCommand(payload any) bool {
	if !w.Ready() {
		return false
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return false
	}
	encoded = append(encoded, '\n')
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	if w.closed.Load() {
		return false
	}
	_, err = w.stdin.Write(encoded)
	return err == nil
}

func (w *PhysicsWorker) SetWorldActive(
	worldID string,
	active bool,
	forklifts []protocol.ForkliftState,
	crates []protocol.CargoState,
) {
	if !w.Ready() {
		return
	}
	flSpecs := make([]workerForkliftSpec, 0, len(forklifts))
	for _, fl := range forklifts {
		flSpecs = append(flSpecs, forkliftSpecFromProtocol(fl))
	}
	crSpecs := make([]workerCrateSpec, 0, len(crates))
	for _, cr := range crates {
		crSpecs = append(crSpecs, crateSpecFromProtocol(cr))
	}
	w.sendCommand(struct {
		Op        string               `json:"op"`
		WorldID   string               `json:"worldId"`
		Active    bool                 `json:"active"`
		Forklifts []workerForkliftSpec `json:"forklifts"`
		Crates    []workerCrateSpec    `json:"crates"`
	}{
		Op:        "world_active",
		WorldID:   worldID,
		Active:    active,
		Forklifts: flSpecs,
		Crates:    crSpecs,
	})
}

func (w *PhysicsWorker) UpsertForklift(worldID string, fl protocol.ForkliftState, resetPose bool) {
	if !w.Ready() {
		return
	}
	w.sendCommand(struct {
		Op        string             `json:"op"`
		WorldID   string             `json:"worldId"`
		ResetPose bool               `json:"resetPose"`
		Forklift  workerForkliftSpec `json:"forklift"`
	}{
		Op:        "upsert_forklift",
		WorldID:   worldID,
		ResetPose: resetPose,
		Forklift:  forkliftSpecFromProtocol(fl),
	})
}

func (w *PhysicsWorker) RemoveForklift(worldID string, id string) {
	if !w.Ready() {
		return
	}
	w.sendCommand(struct {
		Op      string `json:"op"`
		WorldID string `json:"worldId"`
		ID      string `json:"id"`
	}{
		Op:      "remove_forklift",
		WorldID: worldID,
		ID:      id,
	})
}

func (w *PhysicsWorker) UpsertCrate(worldID string, cr protocol.CargoState, resetPose bool) {
	if !w.Ready() {
		return
	}
	w.sendCommand(struct {
		Op        string          `json:"op"`
		WorldID   string          `json:"worldId"`
		ResetPose bool            `json:"resetPose"`
		Crate     workerCrateSpec `json:"crate"`
	}{
		Op:        "upsert_crate",
		WorldID:   worldID,
		ResetPose: resetPose,
		Crate:     crateSpecFromProtocol(cr),
	})
}

func (w *PhysicsWorker) RemoveCrate(worldID string, id string) {
	if !w.Ready() {
		return
	}
	w.sendCommand(struct {
		Op      string `json:"op"`
		WorldID string `json:"worldId"`
		ID      string `json:"id"`
	}{
		Op:      "remove_crate",
		WorldID: worldID,
		ID:      id,
	})
}

func (w *PhysicsWorker) SendInput(
	worldID string,
	forkliftID string,
	endTick int,
	items []json.RawMessage,
) {
	if !w.Ready() {
		return
	}
	w.sendCommand(struct {
		Op         string            `json:"op"`
		WorldID    string            `json:"worldId"`
		ForkliftID string            `json:"forkliftId"`
		EndTick    int               `json:"endTick"`
		Items      []json.RawMessage `json:"items"`
	}{
		Op:         "input",
		WorldID:    worldID,
		ForkliftID: forkliftID,
		EndTick:    endTick,
		Items:      items,
	})
}

func (w *PhysicsWorker) StepNow(worldID string, ticks int) {
	if !w.Ready() {
		return
	}
	w.sendCommand(struct {
		Op      string `json:"op"`
		WorldID string `json:"worldId"`
		Ticks   int    `json:"ticks"`
	}{
		Op:      "step_now",
		WorldID: worldID,
		Ticks:   ticks,
	})
}

func (w *PhysicsWorker) Close() {
	if w == nil || !w.closed.CompareAndSwap(false, true) {
		return
	}
	w.writeMu.Lock()
	_, _ = io.WriteString(w.stdin, "{\"op\":\"shutdown\"}\n")
	_ = w.stdin.Close()
	w.writeMu.Unlock()
	select {
	case <-w.doneCh:
	case <-time.After(2 * time.Second):
		if w.cmd.Process != nil {
			_ = w.cmd.Process.Kill()
		}
		<-w.doneCh
	}
}
