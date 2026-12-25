// Copyright (c) 2025 18lii. All rights reserved. Use of this
// source code is governed by the Apache License 2.0, which can
// be found in the LICENSE file.

package configuration

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"time"

	"github.com/go-netcore/abs/configuration"
	"github.com/go-netcore/configuration/internal"
	"github.com/go-netcore/core"
	"github.com/go-netcore/core/IO"
	"github.com/go-netcore/core/logging"
	"github.com/go-netcore/core/threading"
)

// watcherProperty 是保留的构建器属性名，不允许用户写入。
const watcherProperty = "__watcher"

// sourceEntry 保存配置源、延迟工厂、provider 以及文件监听状态。
type sourceEntry struct {
	source    configuration.IConfigurationSource
	factory   func() configuration.IConfigurationSource
	provider  configuration.IConfigurationProvider
	watched   bool
	watchPath string
}

// initialLoadError 记录首次加载错误，供 Build 释放构建锁后统一上报。
type initialLoadError struct {
	source configuration.IConfigurationSource
	err    error
	fatal  bool
}

// builderState 表示 Builder 的生命周期状态。
type builderState uint8

// Builder 生命周期状态常量。
const (
	// builderStateCreated 表示 Builder 已创建且仍允许修改配置。
	builderStateCreated builderState = iota
	// builderStateBuilding 表示 Builder 正在执行 Build。
	builderStateBuilding
	// builderStateBuilt 表示 Builder 已成功构建 Root。
	builderStateBuilt
	// builderStateClosed 表示 Builder 已关闭，不能再构建。
	builderStateClosed
	// builderStateFailed 表示首次加载失败，进入不可重试的失败状态。
	builderStateFailed
)

// reloadTarget 表示一次待处理的配置重载目标。
type reloadTarget struct {
	source   configuration.IConfigurationSource
	provider configuration.IConfigurationProvider
}

// sourceWatch 保存单个配置源的监听状态，并合并激活前发生的变更。
type sourceWatch struct {
	_mu       sync.Mutex
	_source   configuration.IConfigurationSource
	_provider configuration.IConfigurationProvider
	_queue    *reloadQueue
	_active   bool
	_pending  bool
}

// newSourceWatch 创建配置源监听状态。
func newSourceWatch(source configuration.IConfigurationSource, queue *reloadQueue) *sourceWatch {
	return &sourceWatch{_source: source, _queue: queue}
}

// bind 将文件监听绑定到指定的配置 provider。
func (t *sourceWatch) bind(provider configuration.IConfigurationProvider) {
	t._mu.Lock()
	t._provider = provider
	t._mu.Unlock()
}

// markPending 记录监听激活前已经发生的文件变更。
func (t *sourceWatch) markPending() {
	t._mu.Lock()
	t._pending = true
	t._mu.Unlock()
}

// activate 激活监听，并在存在预变更时提交一次重载。
func (t *sourceWatch) activate() {
	t._mu.Lock()
	t._active = true
	pending := t._pending
	t._pending = false
	provider := t._provider
	t._mu.Unlock()
	if pending && provider != nil {
		t._queue.enqueue(reloadTarget{source: t._source, provider: provider})
	}
}

// onChanged 将文件变更非阻塞地提交到串行重载队列。
func (t *sourceWatch) onChanged([]any) {
	t._mu.Lock()
	if !t._active {
		t._pending = true
		t._mu.Unlock()
		return
	}
	provider := t._provider
	t._mu.Unlock()
	if provider != nil {
		t._queue.enqueue(reloadTarget{source: t._source, provider: provider})
	}
}

// reloadQueue 串行处理配置重载请求，并合并同一 provider 的待处理任务。
type reloadQueue struct {
	_mu       sync.Mutex
	_builder  *Builder
	_pending  []reloadTarget
	_signal   chan struct{}
	_done     chan struct{}
	_stopped  bool
	_stopOnce sync.Once
}

// newReloadQueue 创建并启动后台串行重载 worker。
func newReloadQueue(builder *Builder) *reloadQueue {
	queue := &reloadQueue{
		_builder: builder,
		_pending: make([]reloadTarget, 0),
		_signal:  make(chan struct{}, 1),
		_done:    make(chan struct{}),
	}
	threading.QueueWorkItem(func(...any) { queue.run() }, func(err error) {
		builder._logger.Error("configuration reload worker failed: %v", err)
	})
	return queue
}

// enqueue 添加或替换待处理重载目标，并通过容量为 1 的信号唤醒 worker。
func (t *reloadQueue) enqueue(target reloadTarget) {
	t._mu.Lock()
	if t._stopped {
		t._mu.Unlock()
		return
	}
	replaced := false
	for index := range t._pending {
		if sameProvider(t._pending[index].provider, target.provider) {
			t._pending[index] = target
			replaced = true
			break
		}
	}
	if !replaced {
		t._pending = append(t._pending, target)
	}
	t._mu.Unlock()

	select {
	case t._signal <- struct{}{}:
	default:
	}
}

// run 持续取出待处理目标并串行执行配置重载。
func (t *reloadQueue) run() {
	for {
		if t.isStopped() {
			return
		}
		targets := t.takePending()
		if len(targets) == 0 {
			select {
			case <-t._signal:
				continue
			case <-t._done:
				return
			}
		}
		for _, target := range targets {
			if t.isStopped() {
				t._builder._logger.Warning("configuration reload worker stopped before processing queued reloads")
				return
			}
			t._builder.processReload(target)
		}
	}
}

// takePending 原子取出并清空当前待处理的重载目标。
func (t *reloadQueue) takePending() []reloadTarget {
	t._mu.Lock()
	defer t._mu.Unlock()
	if len(t._pending) == 0 {
		return nil
	}
	targets := t._pending
	t._pending = nil
	return targets
}

// isStopped 判断重载队列是否已经停止。
func (t *reloadQueue) isStopped() bool {
	t._mu.Lock()
	defer t._mu.Unlock()
	return t._stopped
}

// stop 停止重载队列并丢弃尚未处理的任务。
func (t *reloadQueue) stop() {
	t._stopOnce.Do(func() {
		t._mu.Lock()
		t._stopped = true
		pending := len(t._pending)
		t._pending = nil
		t._mu.Unlock()
		if pending > 0 {
			t._builder._logger.Warning("discarded %d pending configuration reload(s) during close", pending)
		}
		close(t._done)
	})
}

// sameProvider 判断两个 provider 是否为同一个可比较实例。
func sameProvider(left, right configuration.IConfigurationProvider) bool {
	leftType := reflect.TypeOf(left)
	if leftType == nil || leftType != reflect.TypeOf(right) || !leftType.Comparable() {
		return false
	}
	return left == right
}

// Builder is implementation of IConfigurationBuilder.
type Builder struct {
	_mu          sync.Mutex
	_buildMu     sync.Mutex
	_state       builderState
	_basePath    string
	_entries     []sourceEntry
	_properties  map[string]any
	_reloadDelay time.Duration
	_handler     core.A1[configuration.IFileLoadExceptionContext]
	_watcher     *IO.FileWatcher
	_logger      logging.ILogger
	_initialLoad []initialLoadError
	_reloadQueue *reloadQueue
}

// Ctor initializes a Builder with default settings and a private file watcher.
func (t *Builder) Ctor() {
	t._state = builderStateCreated
	t._entries = make([]sourceEntry, 0)
	t._properties = make(map[string]any)
	t._basePath, _ = os.Getwd()
	t._reloadDelay = 5 * time.Second
	t._watcher = core.New[*IO.FileWatcher]()
	t._logger = core.New[*logging.Logger]()
}

// ensureMutableLocked 在持有锁时校验 Builder 是否仍处于可修改状态。
func (t *Builder) ensureMutableLocked() {
	if t._state != builderStateCreated {
		panic("configuration builder is immutable after Build or Close")
	}
}

// ReloadDelay returns the property controlling the file-status polling interval.
// It is not a debounce delay and can only be changed while the Builder is in
// the Created state.
func (t *Builder) ReloadDelay() core.Property[time.Duration] {
	return core.PropertyFactory(func() time.Duration {
		t._mu.Lock()
		defer t._mu.Unlock()
		return t._reloadDelay
	}, func(delay time.Duration) {
		t._mu.Lock()
		defer t._mu.Unlock()
		t.ensureMutableLocked()
		if delay <= 0 {
			panic("configuration reload delay must be positive")
		}
		t._reloadDelay = delay
	})
}

// Properties returns a snapshot of the user-defined builder properties.
// Use SetProperty and GetProperty when concurrent access is possible.
func (t *Builder) Properties() map[string]any {
	t._mu.Lock()
	defer t._mu.Unlock()
	properties := make(map[string]any, len(t._properties))
	for key, value := range t._properties {
		properties[key] = internal.SnapshotValue(value)
	}
	return properties
}

// SetProperty sets a user-defined builder property under the builder lock.
func (t *Builder) SetProperty(key string, value any) {
	t._mu.Lock()
	defer t._mu.Unlock()
	t.ensureMutableLocked()
	if key == watcherProperty {
		panic("configuration builder property is reserved: " + key)
	}
	t._properties[key] = internal.SnapshotValue(value)
}

// GetProperty retrieves a user-defined builder property under the builder lock.
func (t *Builder) GetProperty(key string) (any, bool) {
	t._mu.Lock()
	defer t._mu.Unlock()
	value, ok := t._properties[key]
	if !ok {
		return nil, false
	}
	return internal.SnapshotValue(value), true
}

// GetFileWatcher returns the builder-owned file watcher. It is intentionally
// separate from Properties so the watcher is never exposed through a mutable map.
func (t *Builder) GetFileWatcher() *IO.FileWatcher {
	return t._watcher
}

// Sources retrieves all configuration sources of the current builder. Returned
// source objects are live; do not mutate their properties after Build.
func (t *Builder) Sources() []configuration.IConfigurationSource {
	t._mu.Lock()
	defer t._mu.Unlock()
	sources := make([]configuration.IConfigurationSource, 0, len(t._entries))
	for _, entry := range t._entries {
		if entry.source != nil {
			sources = append(sources, entry.source)
		}
	}
	return sources
}

// Add configuration source to the current builder.
func (t *Builder) Add(source configuration.IConfigurationSource) configuration.IConfigurationBuilder {
	t._mu.Lock()
	defer t._mu.Unlock()
	t.ensureMutableLocked()
	if source == nil {
		panic("configuration source cannot be nil")
	}
	t.prepareSourceLocked(source)
	t._entries = append(t._entries, sourceEntry{source: source})
	return t
}

// prepareSourceLocked 在持有锁时校验配置源并补充 Builder 的默认基准目录。
func (t *Builder) prepareSourceLocked(source configuration.IConfigurationSource) {
	if source == nil {
		panic("configuration source cannot be nil")
	}
	if source.Path().Get() == "" {
		panic("configuration source path cannot be empty")
	}
	if source.BasePath().Get() == "" {
		source.BasePath().Set(t._basePath)
	}
}

// AddJsonFile adds a JSON file source. The file is loaded during Build.
// optional controls whether a first-load failure is fatal, and reloadOnChange
// controls whether the file is watched and reloaded.
func (t *Builder) AddJsonFile(path string, optional, reloadOnChange bool) IConfigurationBuilder {
	if path == "" {
		panic("configuration file path cannot be empty")
	}
	t.AddJsonFileByFactory(func(source configuration.IConfigurationSource) {
		source.Path().Set(path)
	}, optional, reloadOnChange)
	return t
}

// AddJsonFileByFactory adds a deferred JSON file source. action runs during
// Build and may configure the source's path, file provider, or error handler.
// optional and reloadOnChange have the same meaning as in AddJsonFile.
func (t *Builder) AddJsonFileByFactory(action func(source configuration.IConfigurationSource), optional, reloadOnChange bool) IConfigurationBuilder {
	t._mu.Lock()
	defer t._mu.Unlock()
	t.ensureMutableLocked()
	if action == nil {
		panic("configuration source factory cannot be nil")
	}
	t._entries = append(t._entries, sourceEntry{
		factory: func() configuration.IConfigurationSource {
			t._mu.Lock()
			basePath := t._basePath
			t._mu.Unlock()
			source := core.New[*internal.JsonConfigurationSource](basePath, optional, reloadOnChange)
			action(source)
			return source
		},
	})
	return t
}

// SetBasePath set the root path of the configuration file.
func (t *Builder) SetBasePath(path string) configuration.IConfigurationBuilder {
	if path == "" {
		var err error
		path, err = os.Getwd()
		if err != nil {
			panic("cannot resolve configuration base path: " + err.Error())
		}
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		panic("cannot resolve configuration base path: " + err.Error())
	}
	t._mu.Lock()
	defer t._mu.Unlock()
	t.ensureMutableLocked()
	t._basePath = absolute
	return t
}

// SetFileLoadExceptionHandler set a handler for handling file read exceptions.
func (t *Builder) SetFileLoadExceptionHandler(handler core.A1[configuration.IFileLoadExceptionContext]) {
	t._mu.Lock()
	defer t._mu.Unlock()
	t.ensureMutableLocked()
	t._handler = handler
}

// GetFileLoadExceptionHandler get a handler for handling file read exceptions.
func (t *Builder) GetFileLoadExceptionHandler() core.A1[configuration.IFileLoadExceptionContext] {
	t._mu.Lock()
	defer t._mu.Unlock()
	return t._handler
}

// RegisterInitialLoadError records a provider's first-load failure. The builder
// reports it after releasing Build's serialization lock. This method is an
// integration hook for configuration source implementations; application code
// must use SetFileLoadExceptionHandler instead.
func (t *Builder) RegisterInitialLoadError(source configuration.IConfigurationSource, err error, fatal bool) {
	if err == nil {
		return
	}
	t._mu.Lock()
	t._initialLoad = append(t._initialLoad, initialLoadError{source: source, err: err, fatal: fatal})
	t._mu.Unlock()
}

// Build configurator root instance.
func (t *Builder) Build() configuration.IConfigurationRoot {
	t._buildMu.Lock()
	buildLocked := true
	started := false
	defer func() {
		if recovered := recover(); recovered != nil {
			if buildLocked {
				if started {
					t.failBuild()
				}
				t._buildMu.Unlock()
			}
			panic(recovered)
		}
		if buildLocked {
			t._buildMu.Unlock()
		}
	}()

	t._mu.Lock()
	state := t._state
	if state == builderStateCreated {
		t._state = builderStateBuilding
		started = true
	}
	t._mu.Unlock()
	if !started {
		t._buildMu.Unlock()
		buildLocked = false
		switch state {
		case builderStateBuilding:
			panic("configuration builder is already building")
		case builderStateBuilt:
			panic("configuration builder can only build one root")
		case builderStateClosed:
			panic("configuration builder is closed")
		case builderStateFailed:
			panic("configuration builder cannot be rebuilt after a failed Build")
		default:
			panic("configuration builder has an invalid lifecycle state")
		}
	}

	t._mu.Lock()
	t._initialLoad = nil
	entries := append([]sourceEntry(nil), t._entries...)
	basePath := t._basePath
	delay := t._reloadDelay
	if t._reloadQueue == nil {
		t._reloadQueue = newReloadQueue(t)
	}
	queue := t._reloadQueue
	t._mu.Unlock()

	// Materialize deferred sources outside the builder lock. This preserves the
	// caller's Add order and lets a source factory safely call back into Builder.
	for index := range entries {
		if entries[index].source != nil {
			continue
		}
		if entries[index].factory == nil {
			panic("configuration source entry has neither source nor factory")
		}
		source := entries[index].factory()
		if source == nil {
			panic("configuration source factory returned nil")
		}
		t.prepareSource(source, basePath)
		entries[index].source = source
		entries[index].factory = nil
	}

	t._mu.Lock()
	for index := 0; index < len(entries) && index < len(t._entries); index++ {
		t._entries[index].source = entries[index].source
		t._entries[index].factory = nil
	}
	t._mu.Unlock()

	t._mu.Lock()
	properties := make(map[string]any, len(t._properties))
	for key, value := range t._properties {
		if key == watcherProperty {
			continue
		}
		properties[key] = value
	}
	t._mu.Unlock()

	watches := make([]*sourceWatch, 0, len(entries))
	for index := range entries {
		source := entries[index].source
		provider := entries[index].provider
		reloadOnChange := source.ReloadOnChange().Get()
		watchPath := sourceWatchPath(source)

		var watch *sourceWatch
		watchAttempted := false
		var watchErr error
		if reloadOnChange && watchPath != "" {
			source.EnsureDefaults(t)
			if source.FileProvider().Get() != nil {
				watchAttempted = true
				watch, watchErr = t.registerWatch(source, queue)
				if watch != nil {
					entries[index].watched = true
					entries[index].watchPath = watchPath
					t.updateEntry(index, func(entry *sourceEntry) {
						entry.watched = true
						entry.watchPath = watchPath
					})
					watches = append(watches, watch)
				}
			}
		}

		if provider == nil {
			provider = source.Build(t)
			if provider == nil {
				panic(fmt.Sprintf("configuration source %q returned a nil provider", source.Path().Get()))
			}
			entries[index].provider = provider
			t.updateEntry(index, func(entry *sourceEntry) { entry.provider = provider })
		}

		if watch != nil {
			watch.bind(provider)
		}

		if !reloadOnChange {
			t.stopWatching(&entries[index])
			t.updateEntry(index, func(entry *sourceEntry) {
				entry.watched = false
				entry.watchPath = ""
			})
			continue
		}

		if watchPath == "" {
			continue
		}

		if watch == nil && !watchAttempted {
			watch, watchErr = t.registerWatch(source, queue)
			if watch != nil {
				watch.bind(provider)
				entries[index].watched = true
				entries[index].watchPath = watchPath
				t.updateEntry(index, func(entry *sourceEntry) {
					entry.watched = true
					entry.watchPath = watchPath
				})
				watches = append(watches, watch)
			}
		}

		if watchErr != nil {
			t.RegisterInitialLoadError(source, watchErr, false)
		}
	}

	providers := make([]configuration.IConfigurationProvider, 0, len(entries))
	for _, entry := range entries {
		providers = append(providers, entry.provider)
	}
	root := core.New[*Root](providers, properties)
	root._reload = t.enqueueReload
	root._dispose = func() {
		_ = t.Close()
	}

	t._mu.Lock()
	initialErrors := t._initialLoad
	t._initialLoad = nil
	t._mu.Unlock()

	var fatalError error
	var fatalSource configuration.IConfigurationSource
	for _, loadError := range initialErrors {
		if loadError.fatal && fatalError == nil {
			fatalError = loadError.err
			fatalSource = loadError.source
		}
	}
	if fatalError != nil {
		t.failBuild()
	}

	t._mu.Lock()
	if fatalError != nil {
		t._state = builderStateFailed
	} else {
		t._state = builderStateBuilt
	}
	t._mu.Unlock()

	if fatalError == nil {
		for _, watch := range watches {
			watch.activate()
		}
		if len(watches) > 0 {
			t._watcher.Start(delay)
		}
	}

	t._buildMu.Unlock()
	buildLocked = false

	for _, loadError := range initialErrors {
		t.reportLoadError(loadError.source, loadError.err)
	}
	if fatalError != nil {
		panic("load configuration file failed: " + sourcePath(fatalSource) + ": " + fatalError.Error())
	}
	return root
}

// failBuild 停止重载运行时并将 Builder 置为失败终态。
func (t *Builder) failBuild() {
	t.stopRuntime()
	t._mu.Lock()
	t._state = builderStateFailed
	t._mu.Unlock()
}

// stopRuntime 停止共享文件监听器与重载 worker，并清理监听状态。
func (t *Builder) stopRuntime() {
	t._mu.Lock()
	queue := t._reloadQueue
	t._reloadQueue = nil
	paths := make([]string, 0, len(t._entries))
	for index := range t._entries {
		if !t._entries[index].watched {
			continue
		}
		if t._entries[index].watchPath != "" {
			paths = append(paths, t._entries[index].watchPath)
		}
		t._entries[index].watched = false
		t._entries[index].watchPath = ""
	}
	t._mu.Unlock()
	seen := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		t._watcher.Unwatch(path)
	}
	t._watcher.Stop()
	if queue != nil {
		queue.stop()
	}
}

// prepareSource 在无锁阶段校验延迟创建的配置源并补充默认基准目录。
func (t *Builder) prepareSource(source configuration.IConfigurationSource, basePath string) {
	if source == nil {
		panic("configuration source cannot be nil")
	}
	if source.Path().Get() == "" {
		panic("configuration source path cannot be empty")
	}
	if source.BasePath().Get() == "" {
		source.BasePath().Set(basePath)
	}
}

// updateEntry 在 Builder 锁内更新指定索引的配置源条目。
func (t *Builder) updateEntry(index int, update func(*sourceEntry)) {
	t._mu.Lock()
	defer t._mu.Unlock()
	if index >= len(t._entries) {
		return
	}
	update(&t._entries[index])
}

// stopWatching 取消指定配置源的文件监听并清除监听状态。
func (t *Builder) stopWatching(entry *sourceEntry) {
	if !entry.watched {
		return
	}
	if entry.watchPath != "" {
		t._watcher.Unwatch(entry.watchPath)
	}
	entry.watched = false
	entry.watchPath = ""
}

// sourceWatchPath 返回配置源解析后的文件监听路径。
func sourceWatchPath(source configuration.IConfigurationSource) string {
	path := source.Path().Get()
	if path == "" {
		return ""
	}
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(source.BasePath().Get(), path)
}

// registerWatch 注册文件变更回调，并记录注册时已经发生的变更。
func (t *Builder) registerWatch(source configuration.IConfigurationSource, queue *reloadQueue) (*sourceWatch, error) {
	token, err := watchSource(source)
	if err != nil {
		return nil, err
	}
	watch := newSourceWatch(source, queue)
	token.RegisterChangeCallback(watch.onChanged)
	if token.HasChange() {
		watch.markPending()
	}
	return watch, nil
}

// watchSource 调用配置源文件提供程序的监听能力，并将 panic 转换为错误。
func watchSource(source configuration.IConfigurationSource) (token core.IChangeToken, err error) {
	provider := source.FileProvider().Get()
	if provider == nil {
		return nil, fmt.Errorf("configuration source %q has no file provider", source.Path().Get())
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			token = nil
			err = fmt.Errorf("cannot watch configuration source %q: %v", source.Path().Get(), recovered)
		}
	}()
	if watchable, ok := provider.(interface {
		TryWatch() (core.IChangeToken, error)
	}); ok {
		return watchable.TryWatch()
	}
	return provider.Watch(), nil
}

// enqueueReload 将 provider 重载请求提交到 Builder 的串行队列。
func (t *Builder) enqueueReload(provider configuration.IConfigurationProvider) {
	target := reloadTarget{source: sourceOfProvider(provider), provider: provider}
	t._mu.Lock()
	queue := t._reloadQueue
	t._mu.Unlock()
	if queue == nil {
		t._logger.Warning("configuration reload ignored: builder reload runtime is not running")
		return
	}
	queue.enqueue(target)
}

// sourceOfProvider 尝试从配置 provider 反查其所属配置源。
func sourceOfProvider(provider configuration.IConfigurationProvider) configuration.IConfigurationSource {
	fileProvider, ok := provider.(interface {
		Source() configuration.IFileConfigurationSource
	})
	if !ok || fileProvider.Source() == nil {
		return nil
	}
	source, _ := fileProvider.Source().(configuration.IConfigurationSource)
	return source
}

// processReload 执行一次配置重载，并在失败时通过统一路径上报错误。
func (t *Builder) processReload(target reloadTarget) {
	err := t.loadProvider(target.provider)
	if err == nil {
		return
	}
	if target.source == nil {
		target.source = sourceOfProvider(target.provider)
	}
	t.reportReloadError(target.source, target.provider, err)
}

// loadProvider 优先调用 LoadWithError，并隔离加载过程中产生的 panic。
func (t *Builder) loadProvider(provider configuration.IConfigurationProvider) (err error) {
	if provider == nil {
		return fmt.Errorf("configuration provider cannot be nil")
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("configuration reload failed: %v", recovered)
		}
	}()
	if loader, ok := provider.(interface{ LoadWithError() error }); ok {
		return loader.LoadWithError()
	}
	provider.Load()
	return nil
}

// reportReloadError 上报重载错误，并隔离用户错误处理器中的 panic。
func (t *Builder) reportReloadError(source configuration.IConfigurationSource, provider configuration.IConfigurationProvider, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			t._logger.Error("configuration load error handler panic: %v", recovered)
		}
	}()
	if source == nil {
		t.reportProviderLoadError(provider, err)
		return
	}
	t.reportLoadError(source, err)
}

// reportProviderLoadError 在无法定位配置源时按 provider 名称上报加载错误。
func (t *Builder) reportProviderLoadError(provider configuration.IConfigurationProvider, err error) {
	path := "configuration"
	if provider != nil && provider.Name() != "" {
		path = provider.Name()
	}
	t._logger.Error("configuration source %s: %v", path, err)
	handler := t.GetFileLoadExceptionHandler()
	if handler != nil {
		handler.Invoke(internal.NewFileLoadExceptionContext(path, err))
	}
}

// reportLoadError 记录并分发配置加载错误，source 处理器优先于 Builder 处理器。
func (t *Builder) reportLoadError(source configuration.IConfigurationSource, err error) {
	path := sourcePath(source)
	t._logger.Error("configuration source %s: %v", path, err)
	context := internal.NewFileLoadExceptionContext(path, err)
	if source != nil {
		if handler := source.OnLoadError().Get(); handler != nil {
			handler.Invoke(context)
			return
		}
	}
	if handler := t.GetFileLoadExceptionHandler(); handler != nil {
		handler.Invoke(context)
	}
}

// sourcePath 返回用于日志和错误上下文的配置源完整路径。
func sourcePath(source configuration.IConfigurationSource) string {
	if source == nil {
		return "configuration"
	}
	path := source.Path().Get()
	if path == "" {
		return "configuration"
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(source.BasePath().Get(), path)
	}
	return path
}

// Get returns all materialized configuration sources.
func (t *Builder) Get() []configuration.IConfigurationSource {
	return t.Sources()
}

// Close stops the shared watcher and reload worker. Close is idempotent. A
// successful Build owns the only reload generation; a closed or failed Builder
// cannot be built again. Closing a Failed Builder leaves it Failed.
func (t *Builder) Close() error {
	t._buildMu.Lock()
	defer t._buildMu.Unlock()
	t._mu.Lock()
	if t._state != builderStateFailed {
		t._state = builderStateClosed
	}
	t._mu.Unlock()
	t.stopRuntime()
	return nil
}
