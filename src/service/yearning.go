// Copyright 2019 HenryYee.
//
// Licensed under the AGPL, Version 3.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//    https://www.gnu.org/licenses/agpl-3.0.en.html
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// See the License for the specific language governing permissions and
// limitations under the License.

package service

import (
	"Yearning-go/src/handler/order/audit"
	"Yearning-go/src/lib/localadmin"
	"Yearning-go/src/lib/observability"
	"Yearning-go/src/lib/sso"
	"Yearning-go/src/model"
	"Yearning-go/src/router"
	"context"
	"encoding/json"
	"engine/governance"
	"errors"
	"fmt"
	"github.com/cookieY/yee"
	"github.com/cookieY/yee/logger"
	"github.com/cookieY/yee/middleware"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// loadDBInit 加载全局配置到进程内缓存。
// 解析失败必须中断启动：否则查询行数上限等会静默变成零值。
func loadDBInit() error {
	if err := model.DB().First(&model.GloPer).Error; err != nil {
		return err
	}
	var message model.Message
	var other model.Other
	var ai model.AI
	brand := model.Brand{ProductName: model.DefaultProductName}
	if model.GloPer.Brand != nil {
		if err := json.Unmarshal(model.GloPer.Brand, &brand); err != nil {
			return fmt.Errorf("load brand configuration: %w", err)
		}
	}
	if strings.TrimSpace(brand.ProductName) == "" {
		brand.ProductName = model.DefaultProductName
	}
	if model.GloPer.Message != nil {
		if err := json.Unmarshal(model.GloPer.Message, &message); err != nil {
			return err
		}
	}
	if model.GloPer.Other != nil {
		if err := json.Unmarshal(model.GloPer.Other, &other); err != nil {
			return err
		}
	}
	if model.GloPer.AI != nil {
		if err := json.Unmarshal(model.GloPer.AI, &ai); err != nil {
			return err
		}
	}
	model.GloMessage.Store(&message)
	model.GloOther.Store(&other)
	model.GloAI.Store(&ai)
	model.GloBrand.Store(&brand)
	return nil
}

func StartYearning(port string) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx, port); err != nil {
		logger.DefaultLogger.Errorf("Yearning: %v", err)
		os.Exit(1)
	}
}

func serve(parent context.Context, port string) error {
	if model.C.LocalAdmin.Enable && !localadmin.ValidOrigin(model.C.LocalAdmin.Origin) {
		return errors.New("LocalAdmin.Origin 必须为不带路径的 HTTPS 站点地址，或留空仅供回环访问")
	}
	if !model.EnterpriseEnabled() && !model.C.LocalAdmin.Enable {
		return errors.New("请配置企业统一登录或常驻本地管理员")
	}
	cors, err := corsMiddleware(model.C.General.CorsOrigins)
	if err != nil {
		return fmt.Errorf("跨域配置无效: %w", err)
	}
	if model.C.General.DisableInstanceLock {
		return errors.New("持久执行队列要求启用主程序单实例锁")
	}
	config, err := governance.Load(os.Getenv("YEARNING_RESOURCE_CONFIG"))
	if err != nil {
		return fmt.Errorf("资源预算配置无效: %w", err)
	}
	standby := false
	if raw := os.Getenv("YEARNING_STANDBY"); raw != "" {
		standby, err = strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("YEARNING_STANDBY: %w", err)
		}
	}
	ln, err := listenAPI(port)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	gate := &primaryGate{}
	server := &http.Server{Handler: gate, BaseContext: func(net.Listener) context.Context { return ctx },
		ConnContext: func(ctx context.Context, c net.Conn) context.Context { return context.WithValue(ctx, connKey{}, c) }}
	stopped := make(chan error, 1)
	go func() { err := server.Serve(ln); stopped <- err; cancel() }()
	lock, err := elect(ctx, standby, lockInterval, func(probe context.Context) (primaryLock, error) { return grabLock(probe, model.SQLPool()) })
	if err == nil {
		primary := primaryTerm{gate: gate, interval: lockInterval, grace: 30 * time.Second,
			initialize: func(ctx context.Context) (http.Handler, error) {
				audit.ConfigureAdmission(ctx, config)
				UpdateData()
				if err := loadDBInit(); err != nil {
					return nil, fmt.Errorf("全局配置加载失败: %w", err)
				}
				// Install a validated provider before routes and workers start. Never mutate
				// authentication settings under active requests or in-flight login flows.
				if err := model.ApplyPlatformOIDC(model.GloPer.OIDCProvider); err != nil {
					model.DefaultLogger.Errorf("OIDC Provider 未启用，保留常驻管理员入口: %v", err)
				}
				if err := checkAdminSetup(model.DB()); err != nil {
					return nil, err
				}
				if err := audit.RecoverExecutionQueue(ctx); err != nil {
					return nil, fmt.Errorf("持久执行队列启动对账失败: %w", err)
				}
				return businessHandler(cors), nil
			},
			tasks: []func(context.Context){audit.RunExecutionQueue, runCron, reconcileOSC, assistantRetention, sso.Cleanup},
		}
		if standby {
			// Give the previous owner time to detect a broken session before migration.
			primary.settle = 2*lockInterval + lockTimeout
		}
		err = primary.run(ctx, lock)
		if err != nil {
			return err
		}
	} else if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		err = nil
	}
	shutdown, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	shutdownErr := server.Shutdown(shutdown)
	serveErr := <-stopped
	if errors.Is(serveErr, http.ErrServerClosed) {
		serveErr = nil
	}
	return errors.Join(err, shutdownErr, serveErr)
}

// Containers use the default interface; native installations can bind loopback.
func listenAPI(port string) (net.Listener, error) {
	if ip := os.Getenv("YEARNING_BIND_IP"); ip != "" {
		if net.ParseIP(ip) == nil {
			return nil, errors.New("YEARNING_BIND_IP must be an IP address")
		}
		return net.Listen("tcp", net.JoinHostPort(ip, port))
	}
	return net.Listen("tcp", ":"+port)
}

func businessHandler(cors yee.HandlerFunc) http.Handler {
	e := yee.New()
	e.Use(cors)
	e.Use(middleware.Secure())
	e.Use(middleware.Recovery())
	e.Use(middleware.GzipWithConfig(middleware.GzipConfig{
		Level: 9,
	}))
	observability.Install(e)
	e.SetLogLevel(model.TransferLogLevel())
	router.AddRouter(e)
	return e
}
