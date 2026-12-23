package server

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/controllers"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// listenerStopTimeout bounds how long Stop waits for the events listener. The
// listener cannot return while a handler is running or while it is still
// waiting for its first database connection.
const listenerStopTimeout = 10 * time.Second

type ControllersServer struct {
	KindControllerManager *controllers.KindControllerManager
	SyncController        *controllers.SyncController
	RetentionController   *controllers.EventRetentionController
	Broker                *EventBroker
	SessionFactory        db.SessionFactory

	mu      sync.Mutex // guards the fields below; Start and Stop run on different goroutines
	stopped bool
	cancel  context.CancelFunc
	done    chan struct{}
}

// Start launches the events listener and the background controllers, then
// returns. Only the first call has an effect, and it does nothing after Stop.
func (s *ControllersServer) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || s.cancel != nil {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.cancel = cancel
	s.done = done

	// NewListener blocks until ctx ends, so it needs its own goroutine.
	// Otherwise nothing below it would ever start.
	slog.Info("Kind controller listening for events")
	go func() {
		defer close(done)
		s.SessionFactory.NewListener(ctx, "events", func(id string) {
			s.KindControllerManager.Handle(id)
			if s.Broker != nil {
				s.Broker.Publish(id)
			}
		})
	}()

	// Start sync-the-world controller for missed event recovery
	if s.SyncController != nil {
		s.SyncController.Start()
		slog.Info("Sync controller started for missed event recovery")
	}

	// Start the events table retention job (does nothing when turned off)
	if s.RetentionController != nil {
		s.RetentionController.Start()
	}
}

// Stop stops the events listener first, so no new event is handled, then the
// background controllers and the broker.
func (s *ControllersServer) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
	slog.Info("Stopping controllers server")

	if s.cancel != nil {
		s.cancel()
		select {
		case <-s.done:
		case <-time.After(listenerStopTimeout):
			slog.Warn("Timed out waiting for the events listener to stop", "timeout", listenerStopTimeout)
		}
	}

	if s.SyncController != nil {
		if err := s.SyncController.Stop(); err != nil {
			slog.Error("Error stopping sync controller", "error", err)
		}
	}

	if s.RetentionController != nil {
		if err := s.RetentionController.Stop(); err != nil {
			slog.Error("Error stopping event retention controller", "error", err)
		}
	}

	if s.Broker != nil {
		s.Broker.Close()
	}
	slog.Info("Controllers server stopped")
}

func NewDefaultControllersServer(env *environments.Env) *ControllersServer {
	var eventService services.EventService
	if locator := env.Services.GetService("Events"); locator != nil {
		eventService = locator.(services.EventServiceLocator)()
	}

	broker := NewEventBroker(256, eventService)
	env.Services.SetService("EventBroker", broker)

	lockFactory := db.NewAdvisoryLockFactory(env.Database.SessionFactory)
	kindControllerManager := controllers.NewKindControllerManager(lockFactory, eventService)

	// Create sync controller for missed event recovery
	var syncController *controllers.SyncController
	if eventService != nil {
		syncController = controllers.NewSyncController(
			kindControllerManager,
			eventService,
			controllers.SyncControllerConfig{
				Interval:         5 * time.Minute, // Sync every 5 minutes
				MaxAge:           1 * time.Hour,   // Process events up to 1 hour old
				MaxEventsPerSync: 1000,            // Limit events per sync cycle
			},
		)
	}

	// Create the events table retention job
	var retentionController *controllers.EventRetentionController
	if eventService != nil && env.Config != nil && env.Config.EventRetention != nil {
		rc := env.Config.EventRetention
		retentionController = controllers.NewEventRetentionController(
			eventService,
			lockFactory,
			controllers.EventRetentionConfig{
				Interval:     rc.Interval,
				Retention:    rc.Period,
				MaxAge:       rc.MaxAge,
				BatchSize:    rc.BatchSize,
				BatchPause:   rc.BatchPause,
				InitialDelay: rc.InitialDelay,
			},
		)
	}

	s := &ControllersServer{
		KindControllerManager: kindControllerManager,
		SyncController:        syncController,
		RetentionController:   retentionController,
		Broker:                broker,
		SessionFactory:        env.Database.SessionFactory,
	}

	LoadDiscoveredControllers(s.KindControllerManager, &env.Services)

	return s
}

func NewDefaultHealthCheckServer(env *environments.Env) *HealthCheckServer {
	return NewHealthCheckServer(ServerConfig{
		BindAddress:   env.Config.HealthCheck.BindAddress,
		EnableHTTPS:   env.Config.HealthCheck.EnableHTTPS,
		HTTPSCertFile: env.Config.Server.HTTPSCertFile,
		HTTPSKeyFile:  env.Config.Server.HTTPSKeyFile,
	})
}

func NewDefaultMetricsServer(env *environments.Env) Server {
	return NewMetricsServer(ServerConfig{
		BindAddress:   env.Config.Metrics.BindAddress,
		EnableHTTPS:   env.Config.Metrics.EnableHTTPS,
		HTTPSCertFile: env.Config.Server.HTTPSCertFile,
		HTTPSKeyFile:  env.Config.Server.HTTPSKeyFile,
	})
}

type ControllerRegistrationFunc func(manager *controllers.KindControllerManager, services ServicesInterface)

var controllerRegistry = make(map[string]ControllerRegistrationFunc)

func RegisterController(name string, registrationFunc ControllerRegistrationFunc) {
	controllerRegistry[name] = registrationFunc
}

func LoadDiscoveredControllers(manager *controllers.KindControllerManager, services ServicesInterface) {
	for _, registrationFunc := range controllerRegistry {
		registrationFunc(manager, services)
	}
}
