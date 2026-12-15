package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"acovia.net/terminax/internal/atomicfile"
)

// InstancesFileName is the instance definitions file inside the data directory.
const InstancesFileName = "instances.json"

const instancesFile = InstancesFileName

var errManagerClosed = fmt.Errorf("%w: manager is closed", ErrInvalid)

type diskFile struct {
	Instances []Instance `json:"instances"`
}

// Manager owns the instance list and every running process.
type Manager struct {
	mu        sync.RWMutex
	dir       string
	closed    bool
	processes map[string]*process

	stateMu   sync.Mutex
	stateSubs map[chan struct{}]struct{}
}

// Open loads instances.json from dir. A missing file is an empty panel.
func Open(dir string) (*Manager, error) {
	instances, err := loadInstances(dir)
	if err != nil {
		return nil, err
	}
	manager := &Manager{
		dir:       dir,
		processes: make(map[string]*process, len(instances)),
		stateSubs: make(map[chan struct{}]struct{}),
	}
	for name, instance := range instances {
		manager.processes[name] = newProcess(instance, manager)
	}
	return manager, nil
}

func loadInstances(dir string) (map[string]Instance, error) {
	instances := make(map[string]Instance)
	data, err := os.ReadFile(filepath.Join(dir, instancesFile))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return instances, nil
		}
		return nil, fmt.Errorf("read %s: %w", instancesFile, err)
	}
	var disk diskFile
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&disk); err != nil {
		return nil, fmt.Errorf("parse %s: %w", instancesFile, err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse %s: unexpected trailing data: %v", instancesFile, err)
	}
	if disk.Instances == nil {
		return nil, fmt.Errorf("parse %s: missing \"instances\" list", instancesFile)
	}
	for _, instance := range disk.Instances {
		instance.normalize()
		if err := instance.validate(); err != nil {
			return nil, fmt.Errorf("instance %q: %w", instance.Name, err)
		}
		if _, exists := instances[instance.Name]; exists {
			return nil, fmt.Errorf("instance %q is duplicated", instance.Name)
		}
		instances[instance.Name] = instance
	}
	return instances, nil
}

// Reload re-reads instances.json without restarting the daemon. Running
// processes keep running, updated definitions apply to them, and instances
// removed from disk are terminated.
func (m *Manager) Reload() error {
	instances, err := loadInstances(m.dir)
	if err != nil {
		return err
	}
	var removed []*process
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return errManagerClosed
	}
	for name, p := range m.processes {
		instance, ok := instances[name]
		if !ok {
			delete(m.processes, name)
			removed = append(removed, p)
			continue
		}
		p.setInstance(instance)
	}
	for name, instance := range instances {
		if _, ok := m.processes[name]; !ok {
			m.processes[name] = newProcess(instance, m)
		}
	}
	m.mu.Unlock()
	for _, p := range removed {
		p.terminate()
	}
	m.notifyState()
	return nil
}

func (m *Manager) DataDir() string {
	return m.dir
}

// WatchState subscribes to instance status changes and returns the current
// snapshot. The returned cancel function must be called when done.
func (m *Manager) WatchState() ([]Status, <-chan struct{}, func()) {
	change := make(chan struct{}, 1)
	m.stateMu.Lock()
	m.stateSubs[change] = struct{}{}
	m.stateMu.Unlock()
	statuses := m.Statuses()
	cancel := func() {
		m.stateMu.Lock()
		delete(m.stateSubs, change)
		m.stateMu.Unlock()
	}
	return statuses, change, cancel
}

// NotifyState wakes state subscribers after runtime state that is not held by
// the manager itself changed.
func (m *Manager) NotifyState() {
	m.notifyState()
}

func (m *Manager) notifyState() {
	m.stateMu.Lock()
	for channel := range m.stateSubs {
		select {
		case channel <- struct{}{}:
		default:
		}
	}
	m.stateMu.Unlock()
}

// Statuses returns every instance sorted by name.
func (m *Manager) Statuses() []Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]Status, 0, len(m.processes))
	for _, p := range m.processes {
		result = append(result, p.status())
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}

func (m *Manager) find(name string) (*process, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.processes[name]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	return p, nil
}

func (m *Manager) Status(name string) (Status, error) {
	p, err := m.find(name)
	if err != nil {
		return Status{}, err
	}
	return p.status(), nil
}

func (m *Manager) Create(instance Instance) (Status, error) {
	instance.normalize()
	if err := instance.validate(); err != nil {
		return Status{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	defer m.notifyState()
	if m.closed {
		return Status{}, errManagerClosed
	}
	if _, exists := m.processes[instance.Name]; exists {
		return Status{}, fmt.Errorf("%w: %s", ErrExists, instance.Name)
	}
	p := newProcess(instance, m)
	m.processes[instance.Name] = p
	if err := m.saveLocked(); err != nil {
		delete(m.processes, instance.Name)
		return Status{}, err
	}
	return p.status(), nil
}

func (m *Manager) Update(name string, instance Instance) (Status, error) {
	instance.normalize()
	if err := instance.validate(); err != nil {
		return Status{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	defer m.notifyState()
	if m.closed {
		return Status{}, errManagerClosed
	}
	p, ok := m.processes[name]
	if !ok {
		return Status{}, fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	previous := p.currentInstance()
	instance.CreatedAt = previous.CreatedAt
	renamed := instance.Name != name
	if renamed {
		if _, exists := m.processes[instance.Name]; exists {
			return Status{}, fmt.Errorf("%w: %s", ErrExists, instance.Name)
		}
		delete(m.processes, name)
		m.processes[instance.Name] = p
	}
	p.setInstance(instance)
	if err := m.saveLocked(); err != nil {
		p.setInstance(previous)
		if renamed {
			delete(m.processes, instance.Name)
			m.processes[name] = p
		}
		return Status{}, err
	}
	return p.status(), nil
}

func (m *Manager) Delete(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	defer m.notifyState()
	if m.closed {
		return errManagerClosed
	}
	p, ok := m.processes[name]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	if p.busy() {
		return fmt.Errorf("%w: stop it before deleting", ErrRunning)
	}
	delete(m.processes, name)
	if err := m.saveLocked(); err != nil {
		m.processes[name] = p
		return err
	}
	return nil
}

func (m *Manager) Start(name string) (Status, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed {
		return Status{}, errManagerClosed
	}
	p, ok := m.processes[name]
	if !ok {
		return Status{}, fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	if err := p.start(); err != nil {
		return p.status(), err
	}
	return p.status(), nil
}

func (m *Manager) Stop(name string) (Status, error) {
	p, err := m.find(name)
	if err != nil {
		return Status{}, err
	}
	if err := p.stop(); err != nil {
		return p.status(), err
	}
	return p.status(), nil
}

func (m *Manager) Send(name, text string) error {
	p, err := m.find(name)
	if err != nil {
		return err
	}
	return p.send(text)
}

// ClearConsole drops the buffered console lines of an instance.
func (m *Manager) ClearConsole(name string) error {
	p, err := m.find(name)
	if err != nil {
		return err
	}
	p.clearLines()
	return nil
}

func (m *Manager) Watch(name string) (Snapshot, <-chan Event, func(), error) {
	p, err := m.find(name)
	if err != nil {
		return Snapshot{}, nil, nil, err
	}
	snapshot, events, cancel := p.watch()
	return snapshot, events, cancel, nil
}

// Shutdown kills every running process tree.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	m.closed = true
	processes := make([]*process, 0, len(m.processes))
	for _, p := range m.processes {
		processes = append(processes, p)
	}
	m.mu.Unlock()

	var group sync.WaitGroup
	for _, p := range processes {
		group.Add(1)
		go func(p *process) {
			defer group.Done()
			p.terminate()
		}(p)
	}
	group.Wait()
}

func (m *Manager) saveLocked() error {
	instances := make([]Instance, 0, len(m.processes))
	for _, p := range m.processes {
		instances = append(instances, p.currentInstance())
	}
	sort.Slice(instances, func(i, j int) bool { return instances[i].Name < instances[j].Name })

	data, err := json.MarshalIndent(diskFile{Instances: instances}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode instances: %w", err)
	}
	data = append(data, '\n')

	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	if err := atomicfile.Write(filepath.Join(m.dir, instancesFile), data, 0o644); err != nil {
		return fmt.Errorf("write instances: %w", err)
	}
	return nil
}
