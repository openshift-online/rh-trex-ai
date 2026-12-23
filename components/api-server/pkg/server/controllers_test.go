package server

import (
	"context"
	"testing"
	"time"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/controllers"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// blockingSessionFactory has a NewListener that, like the real ones, returns
// only when its context ends.
type blockingSessionFactory struct {
	db.SessionFactory
	listening chan struct{}
	stopped   chan struct{}
}

func (f *blockingSessionFactory) NewListener(ctx context.Context, _ string, _ func(id string)) {
	close(f.listening)
	<-ctx.Done()
	close(f.stopped)
}

// signalEventService reports when each background controller first uses it.
type signalEventService struct {
	services.EventService
	synced   chan struct{}
	retained chan struct{}
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (e *signalEventService) FindUnreconciled(context.Context, time.Duration) (api.EventList, *errors.ServiceError) {
	signal(e.synced)
	return nil, nil
}

func (e *signalEventService) DeleteReconciledBefore(context.Context, time.Time, int) (int64, *errors.ServiceError) {
	signal(e.retained)
	return 0, nil
}

type freeLockFactory struct{}

func (freeLockFactory) NewAdvisoryLock(context.Context, string, db.LockType) (string, error) {
	return "owner", nil
}

func (freeLockFactory) NewNonBlockingLock(context.Context, string, db.LockType) (string, bool, error) {
	return "owner", true, nil
}

func (freeLockFactory) Unlock(context.Context, string) {}

func newTestControllersServer() (*ControllersServer, *blockingSessionFactory, *signalEventService) {
	factory := &blockingSessionFactory{listening: make(chan struct{}), stopped: make(chan struct{})}
	events := &signalEventService{synced: make(chan struct{}, 1), retained: make(chan struct{}, 1)}
	manager := controllers.NewKindControllerManager(freeLockFactory{}, events)
	return &ControllersServer{
		KindControllerManager: manager,
		SyncController: controllers.NewSyncControllerForTesting(manager, events,
			controllers.SyncControllerConfig{Interval: time.Hour, MaxAge: time.Hour, MaxEventsPerSync: 1}),
		RetentionController: controllers.NewEventRetentionControllerForTesting(events, freeLockFactory{},
			controllers.EventRetentionConfig{Interval: time.Hour, Retention: time.Hour, BatchSize: 1}),
		SessionFactory: factory,
	}, factory, events
}

func returns(f func()) chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	return done
}

func TestControllersServer_ListenerDoesNotBlockBackgroundControllers(t *testing.T) {
	g := NewWithT(t)
	s, factory, events := newTestControllersServer()

	g.Eventually(returns(s.Start), 2*time.Second).Should(BeClosed(), "Start must return")
	g.Eventually(factory.listening, 2*time.Second).Should(BeClosed())
	g.Eventually(events.synced, 2*time.Second).Should(Receive(), "sync controller must run")
	g.Eventually(events.retained, 2*time.Second).Should(Receive(), "retention controller must run")
	g.Expect(factory.stopped).NotTo(BeClosed(), "the listener must still be running")

	s.Start() // a second call must not start a second listener

	g.Eventually(returns(s.Stop), 2*time.Second).Should(BeClosed(), "Stop must return")
	g.Expect(factory.stopped).To(BeClosed(), "Stop must wait for the listener")
}

func TestControllersServer_StartAfterStopDoesNothing(t *testing.T) {
	g := NewWithT(t)
	s, factory, _ := newTestControllersServer()

	s.Stop()
	s.Start()
	g.Consistently(factory.listening, 200*time.Millisecond).ShouldNot(BeClosed())
}
