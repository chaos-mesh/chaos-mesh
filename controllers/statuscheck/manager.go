// Copyright Chaos Mesh Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//

package statuscheck

import (
	"context"
	"sync"

	"github.com/go-logr/logr"
	"github.com/pkg/errors"
	"k8s.io/apimachinery/pkg/types"
	ctrlmanager "sigs.k8s.io/controller-runtime/pkg/manager"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/statuscheck/http"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/recorder"
)

var errManagerShutDown = errors.New("status check manager is shut down")

type Manager interface {
	ctrlmanager.Runnable
	ctrlmanager.LeaderElectionRunnable
	// Add creates new workers for every status check.
	Add(statusCheck v1alpha1.StatusCheck) error
	// Get returns the cached results about the status check.
	Get(statusCheck v1alpha1.StatusCheck) (Result, bool)
	// Delete handles cleaning up the removed status check state, including terminating workers and
	// deleting cached results.
	// This should be called when StatusCheck is deleted.
	Delete(key types.NamespacedName)
	// Complete handles terminating workers, but not deleting cached results.
	// This should be called when StatusCheck is completed.
	Complete(statusCheck v1alpha1.StatusCheck)
}

type manager struct {
	logger        logr.Logger
	eventRecorder recorder.ChaosRecorder

	workers     workerCache
	results     resultCache
	newExecutor newExecutorFunc
}

type newExecutorFunc func(logger logr.Logger, statusCheck v1alpha1.StatusCheck) (Executor, error)

func NewManager(logger logr.Logger, eventRecorder recorder.ChaosRecorder, newExecutorFunc newExecutorFunc) Manager {
	return &manager{
		logger:        logger,
		eventRecorder: eventRecorder,
		workers:       workerCache{workers: make(map[types.NamespacedName]*worker)},
		results:       resultCache{results: make(map[types.NamespacedName]Result)},
		newExecutor:   newExecutorFunc,
	}
}

func (m *manager) Start(ctx context.Context) error {
	<-ctx.Done()
	m.logger.Info("shutting down status check manager")
	m.workers.shutdown()
	return nil
}

func (m *manager) NeedLeaderElection() bool {
	return true
}

func (m *manager) Add(statusCheck v1alpha1.StatusCheck) error {
	if m.workers.isClosed() {
		return errManagerShutDown
	}
	key := types.NamespacedName{Namespace: statusCheck.Namespace, Name: statusCheck.Name}
	if _, ok := m.results.get(key); ok {
		return nil
	}
	m.results.init(key, statusCheck.Status.Records, statusCheck.Status.Count, uint(statusCheck.Spec.RecordsHistoryLimit))

	if statusCheck.IsCompleted() {
		// if status check is completed, there is no need to create a worker
		return errors.New("status check is completed")
	}

	executor, err := m.newExecutor(m.logger, statusCheck)
	if err != nil {
		return errors.Wrap(err, "new executor")
	}
	worker := newWorker(m.logger.WithName("worker").WithValues("statuscheck", key), m.eventRecorder, m, statusCheck, executor)
	if err := m.workers.add(key, worker); err != nil {
		m.results.delete(key)
		return err
	}
	return nil
}

func (m *manager) Get(statusCheck v1alpha1.StatusCheck) (Result, bool) {
	key := types.NamespacedName{Namespace: statusCheck.Namespace, Name: statusCheck.Name}
	result, ok := m.results.get(key)
	if !ok {
		return Result{}, false
	}
	return result, true
}

func (m *manager) Delete(key types.NamespacedName) {
	m.results.delete(key)
	m.workers.delete(key)
}

func (m *manager) Complete(statusCheck v1alpha1.StatusCheck) {
	key := types.NamespacedName{Namespace: statusCheck.Namespace, Name: statusCheck.Name}
	m.workers.delete(key)
}

// workerCache provides cached workers.
type workerCache struct {
	// Map of NamespacedName of StatusCheck -> *worker
	workers map[types.NamespacedName]*worker
	lock    sync.Mutex
	closed  bool
	wg      sync.WaitGroup
}

func (c *workerCache) isClosed() bool {
	c.lock.Lock()
	defer c.lock.Unlock()
	return c.closed
}

func (c *workerCache) add(key types.NamespacedName, w *worker) error {
	c.lock.Lock()
	defer c.lock.Unlock()
	if c.closed {
		return errManagerShutDown
	}
	if _, ok := c.workers[key]; ok {
		return nil
	}
	c.workers[key] = w
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		w.run()
	}()
	return nil
}

func (c *workerCache) delete(key types.NamespacedName) {
	c.lock.Lock()
	w, ok := c.workers[key]
	if ok {
		delete(c.workers, key)
	}
	c.lock.Unlock()
	if ok {
		w.stop()
	}
}

func (c *workerCache) shutdown() {
	c.lock.Lock()
	c.closed = true
	active := make([]*worker, 0, len(c.workers))
	for k, w := range c.workers {
		active = append(active, w)
		delete(c.workers, k)
	}
	c.lock.Unlock()

	for _, w := range active {
		w.stop()
	}
	c.wg.Wait()
}

// resultCache provides cached status check results.
type resultCache struct {
	// Map of NamespacedName of StatusCheck -> *result
	results map[types.NamespacedName]Result
	lock    sync.RWMutex
}

type Result struct {
	Records []v1alpha1.StatusCheckRecord
	Count   int64
	// recordsHistoryLimit defines the number of record to retain.
	recordsHistoryLimit uint
	// lastOutcome and consecutiveCount track the trailing run of identical
	// outcomes. They are kept apart from Records, so trimming the records to
	// recordsHistoryLimit doesn't affect the threshold checks.
	lastOutcome      v1alpha1.StatusCheckOutcome
	consecutiveCount int
}

// thresholdExceeded reports whether the latest outcomes are at least
// threshold consecutive results of the given outcome.
func (r Result) thresholdExceeded(outcome v1alpha1.StatusCheckOutcome, threshold int) bool {
	return r.consecutiveCount > 0 && r.lastOutcome == outcome && r.consecutiveCount >= threshold
}

// trailingRun returns the outcome of the last record and how many records in
// a row at the end have it.
func trailingRun(records []v1alpha1.StatusCheckRecord) (v1alpha1.StatusCheckOutcome, int) {
	if len(records) == 0 {
		return "", 0
	}
	outcome := records[len(records)-1].Outcome
	count := 0
	for i := len(records) - 1; i >= 0 && records[i].Outcome == outcome; i-- {
		count++
	}
	return outcome, count
}

// init should only be called when adding a new worker.
func (c *resultCache) init(key types.NamespacedName, obj []v1alpha1.StatusCheckRecord, count int64, limit uint) {
	c.lock.Lock()
	defer c.lock.Unlock()

	if _, ok := c.results[key]; ok {
		return
	}
	if len(obj) == 0 {
		obj = make([]v1alpha1.StatusCheckRecord, 0)
		count = 0
	}
	// The run before a restart isn't persisted, so seed it from the
	// retained records.
	outcome, consecutive := trailingRun(obj)
	c.results[key] = Result{
		Records:             limitRecords(obj, limit),
		Count:               count,
		recordsHistoryLimit: limit,
		lastOutcome:         outcome,
		consecutiveCount:    consecutive,
	}
}

// append will append the record to the cache and return the updated result.
// It should be only called by worker
func (c *resultCache) append(key types.NamespacedName, obj v1alpha1.StatusCheckRecord) Result {
	c.lock.Lock()
	defer c.lock.Unlock()

	result := c.results[key]
	result.Records = append(result.Records, obj)
	result.Records = limitRecords(result.Records, result.recordsHistoryLimit)
	result.Count++
	if result.consecutiveCount > 0 && result.lastOutcome == obj.Outcome {
		result.consecutiveCount++
	} else {
		result.lastOutcome = obj.Outcome
		result.consecutiveCount = 1
	}
	c.results[key] = result
	return result
}

func (c *resultCache) delete(key types.NamespacedName) {
	c.lock.Lock()
	defer c.lock.Unlock()

	delete(c.results, key)
}

func (c *resultCache) get(key types.NamespacedName) (Result, bool) {
	c.lock.RLock()
	defer c.lock.RUnlock()
	result, ok := c.results[key]
	return result, ok
}

func limitRecords(records []v1alpha1.StatusCheckRecord, limit uint) []v1alpha1.StatusCheckRecord {
	length := len(records)
	if length < int(limit) {
		return records
	}
	return records[length-int(limit):]
}

func newExecutor(logger logr.Logger, statusCheck v1alpha1.StatusCheck) (Executor, error) {
	var executor Executor
	switch statusCheck.Spec.Type {
	case v1alpha1.TypeHTTP:
		if statusCheck.Spec.EmbedStatusCheck == nil || statusCheck.Spec.HTTPStatusCheck == nil {
			// this should not happen, if the webhook works as expected
			return nil, errors.New("illegal status check, http should not be empty")
		}
		executor = http.NewExecutor(
			logger.WithName("http-executor").WithValues("url", statusCheck.Spec.HTTPStatusCheck.RequestUrl),
			statusCheck.Spec.TimeoutSeconds, *statusCheck.Spec.HTTPStatusCheck)
	default:
		return nil, errors.Errorf("unsupported type '%s'", statusCheck.Spec.Type)
	}
	return executor, nil
}
