package server

import (
	"context"
	"errors"
	"fmt"
	"go.uber.org/multierr"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"sync"
	"time"
)

type (
	Callback func(ctx context.Context) error

	EventHooks struct {
		onStart Callback
		onServe Callback
		onStop  Callback
		onError func(error)
	}
)

func (eh *EventHooks) RegisterOnStart(callback Callback) {
	eh.onStart = callback
}

func (eh *EventHooks) OnStart() Callback {
	return eh.onStart
}

func (eh *EventHooks) RegisterOnServe(callback Callback) {
	eh.onServe = callback
}

func (eh *EventHooks) OnServe() Callback {
	return eh.onServe
}

func (eh *EventHooks) RegisterOnStop(callback Callback) {
	eh.onStop = callback
}

func (eh *EventHooks) OnStop() Callback {
	return eh.onStop
}

func (eh *EventHooks) RegisterOnError(callback func(err error)) {
	eh.onError = callback
}

func (eh *EventHooks) OnError() func(err error) {
	return eh.onError
}

type (
	Config struct {
		Endpoint   string
		Router     http.Handler
		EventHooks EventHooks
		Logger     *slog.Logger
	}

	Server struct {
		server   *http.Server
		router   http.Handler
		listener net.Listener

		endpoint string

		eventHooks EventHooks
		logger     *slog.Logger

		shutdownOnce      *sync.Once
		listenerCloseOnce *sync.Once
		wg                *sync.WaitGroup
	}
)

var (
	ErrNoArguments = errors.New("no arguments")
)

func (s *Server) Start(ctx context.Context) {
	if s.router == nil || s.logger == nil {
		if onError := s.eventHooks.OnError(); onError != nil {
			onError(ErrNoArguments)
			return
		}
	}

	s.shutdownOnce = &sync.Once{}
	s.listenerCloseOnce = &sync.Once{}
	s.create()
	s.run(ctx)
}

func (s *Server) Stop() {
	if s.server == nil {
		return
	}

	s.stopWithoutWaiting()

	s.wg.Wait()
}

func (s *Server) Addr() net.Addr {
	if s.listener == nil {
		return nil
	}
	return s.listener.Addr()
}

func (s *Server) create() {
	s.server = &http.Server{
		Handler:           s.router,
		ReadHeaderTimeout: 5 * time.Second,  // Защита от медленных клиентов - 5 секунд на отправку headers
		ReadTimeout:       15 * time.Second, // 15 секунд на полную отправку запроса (headers + body)
		WriteTimeout:      30 * time.Second, // 30 секунд на отправку ответа клиенту
		IdleTimeout:       60 * time.Second, // Keep-alive соединения закрываются после 60 секунд простоя
		MaxHeaderBytes:    1 << 20,          // Максимальный размер headers - 1MB
	}
	if onStop := s.eventHooks.OnStop(); onStop != nil {
		s.server.RegisterOnShutdown(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()

			if err := onStop(ctx); err != nil {
				s.logger.Warn("OnStop failed with error", "err: ", err.Error())
			}
		})
	}
}

func (s *Server) run(ctx context.Context) {
	var err error

	s.listener, err = net.Listen("tcp", s.endpoint)
	if err != nil {
		s.logger.Error("failed to listen", "err: ", err.Error())
		s.notifyError(err)
		return
	}

	defer s.panicRecover()

	// Вызов OnStart-коллбека
	if onStart := s.eventHooks.OnStart(); onStart != nil {
		if err = onStart(ctx); err != nil {
			if listenerCloseErr := s.safeListenerClose(); listenerCloseErr != nil {
				err = aggregateError(err, listenerCloseErr)
			}
			s.logger.Error("OnStart failed with error", "err: ", err.Error())
			s.notifyError(err)
			return
		}
	}

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()

		if err = s.server.Serve(s.listener); err != nil {
			if err != http.ErrServerClosed {
				s.stopWithoutWaiting()
				s.logger.Error("failed to serve", "err: ", err.Error())
			}
			s.notifyError(err)
		}
	}()
	go func() {
		<-ctx.Done()
		s.Stop()
	}()

	// Вызов OnServe-коллбека
	if onServe := s.eventHooks.OnServe(); onServe != nil {
		time.Sleep(100 * time.Millisecond)

		if err = onServe(ctx); err != nil {
			s.Stop()
			if listenerCloseErr := s.safeListenerClose(); listenerCloseErr != nil {
				err = aggregateError(err, listenerCloseErr)
			}
			s.logger.Warn("OnServe failed with error", "err: ", err.Error())
		}
	}
}

func (s *Server) stopWithoutWaiting() {
	s.shutdownOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		if err := s.server.Shutdown(ctx); err != nil {
			s.server = nil
			s.logger.Warn("failed to shutdown server gracefully", "err: ", err.Error())
			if onError := s.eventHooks.OnError(); onError != nil {
				onError(err)
			}
		}
	})
}

func (s *Server) panicRecover() {
	if r := recover(); r != nil {
		s.Stop()
		_ = s.listener.Close()

		stack := debug.Stack()
		s.logger.Error("error", r, "stack", string(stack))
	}
}

// notifyError вызывает onError, если ошибка не nil.
func (s *Server) notifyError(err error) {
	if err != nil && s.eventHooks.onError != nil {
		s.eventHooks.onError(err)
	}
}

func aggregateError(aggErr, newErr error) error {
	if newErr != nil {
		return multierr.Combine(aggErr, newErr)
	}
	return aggErr
}

func (s *Server) safeListenerClose() error {
	var err error

	s.listenerCloseOnce.Do(func() {
		if err = s.listener.Close(); err != nil {
			s.logger.Error("Listener closed with error", "err: ", err.Error())
		}
	})

	return err
}

func New(cfg Config) (Server, error) {
	if cfg.Router == nil {
		return Server{}, fmt.Errorf("%v: router isn't set", ErrNoArguments)
	}

	return Server{
		endpoint:   cfg.Endpoint,
		router:     cfg.Router,
		eventHooks: cfg.EventHooks,
		logger:     cfg.Logger,
		wg:         &sync.WaitGroup{},
	}, nil
}
