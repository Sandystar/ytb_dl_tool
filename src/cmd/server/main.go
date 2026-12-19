//go:build server

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"time"

	"ytb-dl-tool/frontend"
	"ytb-dl-tool/internal/config"
	"ytb-dl-tool/internal/logger"
	"ytb-dl-tool/internal/service"
	"ytb-dl-tool/internal/version"
)

type sseHub struct {
	mu      sync.RWMutex
	clients map[chan []byte]struct{}
}

func newSSEHub() *sseHub {
	return &sseHub{clients: map[chan []byte]struct{}{}}
}

func (h *sseHub) broadcast(event string, data any) {
	payload, err := json.Marshal(map[string]any{
		"event": event,
		"data":  data,
	})
	if err != nil {
		return
	}
	msg := []byte(fmt.Sprintf("data: %s\n\n", payload))
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.clients {
		select {
		case ch <- msg:
		default:
		}
	}
}

func (h *sseHub) serveHTTP(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan []byte, 32)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.clients, ch)
		h.mu.Unlock()
	}()

	_, _ = w.Write([]byte(": connected\n\n"))
	flusher.Flush()

	pingTicker := time.NewTicker(25 * time.Second)
	defer pingTicker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			_, _ = w.Write(msg)
			flusher.Flush()
		case <-pingTicker.C:
			_, _ = w.Write([]byte(": keepalive\n\n"))
			flusher.Flush()
		}
	}
}

type rpcRequest struct {
	Args []json.RawMessage `json:"args"`
}

type rpcResponse struct {
	OK    bool   `json:"ok"`
	Data  any    `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
}

func main() {
	paths, err := config.GetPortableDataDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve portable data dir: %v\n", err)
		os.Exit(1)
	}

	cfgMgr, err := config.NewManager(paths.ConfigFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load base.toml: %v\n", err)
		os.Exit(1)
	}
	rawCfg := cfgMgr.GetRawConfig()

	logMgr, err := logger.NewManager(paths.LogsDir, rawCfg.LogLevel, rawCfg.LogRetentionDays)
	if err != nil {
		fmt.Fprintf(os.Stderr, "init logger: %v\n", err)
		os.Exit(1)
	}

	distFS, err := frontend.DistFS()
	if err != nil {
		slog.Error("load embedded frontend failed", "err", err)
		os.Exit(1)
	}

	hub := newSSEHub()
	appSvc := service.NewAppService("server", paths, cfgMgr, logMgr)
	appSvc.SetEventEmitter(hub.broadcast)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/events", hub.serveHTTP)
	mux.HandleFunc("/api/", makeRPCHandler(appSvc))
	mux.Handle("/", makeSPAHandler(distFS))

	port := rawCfg.ServerPort
	if envPort := strings.TrimSpace(os.Getenv("PORT")); envPort != "" {
		fmt.Sscanf(envPort, "%d", &port)
	}
	addr := fmt.Sprintf(":%d", port)

	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 15 * time.Second,
	}

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		slog.Info("starting web server", "app", version.AppName, "version", version.Version, "addr", addr, "dataDir", paths.DataDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("http server error", "err", err)
			os.Exit(1)
		}
	}()

	<-sigCtx.Done()
	slog.Info("shutting down web server...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	appSvc.Shutdown()
}

var errorInterface = reflect.TypeOf((*error)(nil)).Elem()

func makeRPCHandler(svc *service.AppService) http.HandlerFunc {
	svcVal := reflect.ValueOf(svc)
	disallowed := map[string]bool{
		"SetContext":      true,
		"SetPathPicker":   true,
		"SetEventEmitter": true,
		"Shutdown":        true,
	}

	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if r.Method != http.MethodPost {
			writeRPC(w, http.StatusMethodNotAllowed, rpcResponse{OK: false, Error: "POST required"})
			return
		}

		methodName := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/"), "/")
		if methodName == "" || disallowed[methodName] {
			writeRPC(w, http.StatusNotFound, rpcResponse{OK: false, Error: "unknown RPC method: " + methodName})
			return
		}

		method := svcVal.MethodByName(methodName)
		if !method.IsValid() {
			writeRPC(w, http.StatusNotFound, rpcResponse{OK: false, Error: "method not found: " + methodName})
			return
		}

		body, err := io.ReadAll(io.LimitReader(r.Body, 8*1024*1024))
		if err != nil {
			writeRPC(w, http.StatusBadRequest, rpcResponse{OK: false, Error: err.Error()})
			return
		}

		var req rpcRequest
		if len(strings.TrimSpace(string(body))) > 0 {
			if err := json.Unmarshal(body, &req); err != nil {
				writeRPC(w, http.StatusBadRequest, rpcResponse{OK: false, Error: "invalid JSON payload: " + err.Error()})
				return
			}
		}

		mType := method.Type()
		numIn := mType.NumIn()
		if len(req.Args) != numIn {
			writeRPC(w, http.StatusBadRequest, rpcResponse{
				OK:    false,
				Error: fmt.Sprintf("method %s expects %d arguments, got %d", methodName, numIn, len(req.Args)),
			})
			return
		}

		inVals := make([]reflect.Value, numIn)
		for i := 0; i < numIn; i++ {
			argType := mType.In(i)
			argPtr := reflect.New(argType)
			if err := json.Unmarshal(req.Args[i], argPtr.Interface()); err != nil {
				writeRPC(w, http.StatusBadRequest, rpcResponse{
					OK:    false,
					Error: fmt.Sprintf("invalid argument %d for %s: %v", i, methodName, err),
				})
				return
			}
			inVals[i] = argPtr.Elem()
		}

		outs := method.Call(inVals)
		switch len(outs) {
		case 0:
			writeRPC(w, http.StatusOK, rpcResponse{OK: true})
		case 1:
			if mType.Out(0).Implements(errorInterface) {
				if !outs[0].IsNil() {
					writeRPC(w, http.StatusOK, rpcResponse{OK: false, Error: outs[0].Interface().(error).Error()})
					return
				}
				writeRPC(w, http.StatusOK, rpcResponse{OK: true})
				return
			}
			writeRPC(w, http.StatusOK, rpcResponse{OK: true, Data: outs[0].Interface()})
		case 2:
			if !outs[1].IsNil() {
				writeRPC(w, http.StatusOK, rpcResponse{OK: false, Error: outs[1].Interface().(error).Error()})
				return
			}
			writeRPC(w, http.StatusOK, rpcResponse{OK: true, Data: outs[0].Interface()})
		default:
			writeRPC(w, http.StatusInternalServerError, rpcResponse{OK: false, Error: "unsupported return signature"})
		}
	}
}

func writeRPC(w http.ResponseWriter, status int, resp rpcResponse) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}

func makeSPAHandler(distFS fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(distFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cleanPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if cleanPath == "" || cleanPath == "." {
			cleanPath = "index.html"
		}
		if _, err := fs.Stat(distFS, cleanPath); err != nil {
			indexBytes, iErr := fs.ReadFile(distFS, "index.html")
			if iErr != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(indexBytes)
			return
		}
		fileServer.ServeHTTP(w, r)
	})
}
