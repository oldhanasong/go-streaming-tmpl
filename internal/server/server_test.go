package server

import (
	"context"
	"errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"
)

// TestServerStartAndClose Тест на успешные запуск и остановку сервера (с запросом)
func TestServerStartAndClose(t *testing.T) {
	port, closeFunc, err := freePort()
	require.NoErrorf(t, err, "Failed to get free port")

	// Освобождаем порт
	closeFunc()

	handler := http.NewServeMux()
	handler.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	eh := eventHooks(t)
	eh.RegisterOnError(func(err error) {
		if errors.Is(err, http.ErrServerClosed) {
			return
		}
		assert.NoErrorf(t, err, "Server failed")
	})
	cfg := Config{Endpoint: ":" + port, Router: handler, EventHooks: eh, Logger: slog.Default()}
	srv, err := New(cfg)
	require.NoErrorf(t, err, "Failed to create server:")

	// Старт сервера
	srv.Start(context.Background())
	defer srv.Stop()

	time.Sleep(200 * time.Millisecond)

	// Сервер принимает запросы
	resp, err := http.Get("http://localhost:" + port)
	if err != nil {
		require.NoErrorf(t, err, "Failed to send get")
	}
	assert.Equalf(t, http.StatusOK, resp.StatusCode, "Expected 200 response code, got %d", resp.StatusCode)
}

// TestServerRestart Тест работоспособности сервера после рестарта
func TestServerRestart(t *testing.T) {
	port, closeFunc, err := freePort()
	require.NoErrorf(t, err, "Failed to get free port")

	// Освобождаем порт
	closeFunc()

	handler := http.NewServeMux()
	handler.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	eh := eventHooks(t)
	eh.RegisterOnError(func(err error) {
		if errors.Is(err, http.ErrServerClosed) {
			return
		}
		assert.NoErrorf(t, err, "Server failed")
	})
	cfg := Config{Endpoint: ":" + port, Router: handler, EventHooks: eh, Logger: slog.Default()}
	srv, err := New(cfg)
	require.NoErrorf(t, err, "Failed to create server:")

	// Старт сервера
	srv.Start(context.Background())

	time.Sleep(200 * time.Millisecond)

	// Сервер принимает запросы
	resp, err := http.Get("http://localhost:" + port)
	require.NoErrorf(t, err, "Failed to send get")
	assert.Equalf(t, http.StatusOK, resp.StatusCode, "Expected 200 response code, got %d", resp.StatusCode)

	// Остановка сервера
	srv.Stop()

	// Рестарт сервера
	srv.Start(context.Background())
	defer srv.Stop()

	time.Sleep(200 * time.Millisecond)

	// Сервер принимает запросы
	resp, err = http.Get("http://localhost:" + port)
	require.NoErrorf(t, err, "Failed to send get")
	assert.Equalf(t, http.StatusOK, resp.StatusCode, "Expected 200 response code, got %d", resp.StatusCode)
}

// TestGracefulShutdown Тест изящного завершения сервера
func TestGracefulShutdown(t *testing.T) {
	port, closeFunc, err := freePort()
	require.NoErrorf(t, err, "Failed to get free port")

	// Освобождаем порт
	closeFunc()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	doneCh := make(chan struct{}, 1)
	defer close(doneCh)

	eh := eventHooks(t)
	eh.RegisterOnError(func(callbackErr error) {
		if !errors.Is(callbackErr, http.ErrServerClosed) {
			assert.NoErrorf(t, callbackErr, "Server failed")
		}
		err = callbackErr
		doneCh <- struct{}{}
	})
	cfg := Config{Endpoint: ":" + port, Router: http.NewServeMux(), EventHooks: eh, Logger: slog.Default()}

	// Старт и остановка сервера
	srv, err := New(cfg)
	require.NoErrorf(t, err, "Failed to create server")

	srv.Start(ctx)
	defer srv.Stop()

	cancel()

	// Ожидание остановки сервера (либо по таймауту)
	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
	}

	if err == nil {
		assert.Fail(t, "Expected error http.ErrServerClosed, got nil")
	}
	if !errors.Is(err, http.ErrServerClosed) {
		assert.Errorf(t, err, "Server was not closed")
	}

	// Вывод всех оставшихся ошибок "для протокола"
	t.Log("error: ", err)
}

// TestServerPortAlreadyInUse Тест старта сервера на занятом порте
func TestServerPortAlreadyInUse(t *testing.T) {
	port, closeFunc, err := freePort()
	require.NoErrorf(t, err, "Failed to get free port")

	// Освободим порт по завершению теста - во время теста необходимо оставить занятым
	defer closeFunc()

	err = nil

	eh := eventHooks(t)
	eh.RegisterOnError(func(callbackErr error) {
		if errors.Is(err, http.ErrServerClosed) {
			return
		}
		assert.NoErrorf(t, err, "Server failed")
		err = callbackErr
	})
	cfg := Config{Endpoint: ":" + port, Router: http.NewServeMux(), EventHooks: eh, Logger: slog.Default()}
	srv, err := New(cfg)
	require.NoErrorf(t, err, "Failed to create server")

	srv.Start(context.Background())
	defer srv.Stop()

	if err == nil {
		assert.Fail(t, "Expected error, got nil")
	}
}

// TestPanicRecover Тест перехвата паники
func TestPanicRecover(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			require.Fail(t, "The server did not panic")
		}
	}()

	port, closeFunc, err := freePort()
	require.NoErrorf(t, err, "Failed to get free port")

	// Освобождаем порт
	closeFunc()

	panicErr := errors.New("panic")

	eh := eventHooks(t)
	eh.RegisterOnStart(func(_ context.Context) error {
		t.Log("Starting server")
		panic(panicErr)
	})
	eh.RegisterOnError(func(err error) {
		if errors.Is(err, http.ErrServerClosed) {
			return
		}
		if err == nil {
			require.Fail(t, "Expected error, got nil")
		}
		if !errors.Is(err, panicErr) {
			assert.Fail(t, "Expected panic error, got", err)
		}
	})
	cfg := Config{Endpoint: ":" + port, Router: http.NewServeMux(), EventHooks: eh, Logger: slog.Default()}
	srv, err := New(cfg)
	require.NoErrorf(t, err, "Failed to create server")

	srv.Start(context.Background())

	time.Sleep(200 * time.Millisecond)

	srv.Stop()
}

// TestHooksUsage Тест вызова событийных хуков
func TestHooksUsage(t *testing.T) {
	port, closeFunc, err := freePort()
	require.NoErrorf(t, err, "Failed to get free port")

	// Освобождаем порт
	closeFunc()

	var onStartCalled, OnServeCalled, onStopCalled = false, false, false

	eh := EventHooks{}
	eh.RegisterOnStart(func(_ context.Context) error {
		onStartCalled = true
		return nil
	})
	eh.RegisterOnServe(func(_ context.Context) error {
		OnServeCalled = true
		return nil
	})
	eh.RegisterOnStop(func(_ context.Context) error {
		onStopCalled = true
		return nil
	})
	eh.RegisterOnError(func(err error) {
		if errors.Is(err, http.ErrServerClosed) {
			return
		}
		assert.NoErrorf(t, err, "Server failed")
	})

	cfg := Config{Endpoint: ":" + port, Router: http.NewServeMux(), EventHooks: eh, Logger: slog.Default()}
	srv, err := New(cfg)
	require.NoErrorf(t, err, "Failed to create server")

	srv.Start(context.Background())

	time.Sleep(200 * time.Millisecond)

	srv.Stop()

	assert.True(t, onStartCalled)
	assert.True(t, OnServeCalled)
	assert.True(t, onStopCalled)
}

func eventHooks(t *testing.T) EventHooks {
	hooks := EventHooks{}
	hooks.RegisterOnStart(func(_ context.Context) error {
		t.Log("Starting server")
		return nil
	})
	hooks.RegisterOnServe(func(_ context.Context) error {
		t.Log("Serving server")
		return nil
	})
	hooks.RegisterOnStop(func(_ context.Context) error {
		t.Log("Stopping server")
		return nil
	})
	return hooks
}

func freePort() (string, func(), error) {
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		return "", nil, err
	}

	port := listener.Addr().(*net.TCPAddr).Port
	return strconv.Itoa(port), func() {
		_ = listener.Close()
	}, nil
}
