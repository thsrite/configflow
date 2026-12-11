package routes

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"time"

	"agent/svc"
)

// UninstallHandler 卸载功能处理程序
func UninstallHandler(cfg *Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var nativeInstance nativeAIOInstallation
		if cfg.NativeAIO {
			var err error
			nativeInstance, err = nativeAIOInstallationFor(cfg)
			if err == nil {
				err = nativeInstance.validateDirectory()
			}
			if err != nil {
				deploymentFailure(w, http.StatusConflict, err)
				return
			}
		}
		release, err := AcquireServiceOperation(cfg)
		if err != nil {
			deploymentFailure(w, http.StatusConflict, err)
			return
		}
		if err = deploymentBlocked(cfg); err != nil {
			release()
			deploymentFailure(w, http.StatusConflict, err)
			return
		}
		if err = checkLinuxGatewayUninstall(cfg); err != nil {
			release()
			deploymentFailure(w, http.StatusConflict, err)
			return
		}
		if err = checkOxiDNSHAUninstall(cfg); err != nil {
			release()
			deploymentFailure(w, http.StatusConflict, err)
			return
		}
		unlockReturn, err := prepareUninstallReturnRouting(cfg)
		if err != nil {
			release()
			deploymentFailure(w, http.StatusConflict, err)
			return
		}
		logger.Info("Received uninstall request.")

		// 立即返回成功响应，避免连接中断
		JsonResponse(w, http.StatusOK, StringStatusMessageResponse{
			Message: "Uninstall process started. The agent will be removed in a few seconds.",
			Success: "true",
		})

		// 在 goroutine 中异步执行卸载操作
		go func() {
			defer release()
			defer unlockReturn()
			// 等待 2 秒，确保响应已经发送
			logger.Info("Waiting 2 seconds before starting uninstall...")
			time.Sleep(2 * time.Second)

			logger.Info("Starting uninstall process...")

			// 检测系统类型和 init 系统
			initSystem := detectInitSystem()
			logger.Infof("Detected init system: %s", initSystem)

			if err := RemoveRecoveryInstallation(cfg); err != nil {
				logger.Infof("Uninstall stopped: recovery boot gate cleanup failed: %v", err)
				return
			}
			removeDeployments := "rm -rf -- " + quoteNativeArgument(deploymentRoot(cfg)) + "\n"
			if cfg.NativeAIO {
				if err := nativeInstance.validateDirectory(); err != nil {
					logger.Infof("Native AIO uninstall failed: %v", err)
					return
				}
				script := nativeInstance.uninstallScript() + removeDeployments
				if err := runUninstallScript(nativeInstance.Manager, nativeInstance.Unit, script); err != nil {
					logger.Infof("Native AIO uninstall failed: %v", err)
				}
				return
			}

			if initSystem == "systemd" || initSystem == "openrc" {
				script := standaloneUninstallScript(initSystem) + removeDeployments
				if err := runUninstallScript(initSystem, "configflow-agent", script); err != nil {
					logger.Infof("Agent uninstall failed: %v", err)
				}
				return
			}
			for _, path := range []string{"/usr/local/bin/configflow-agent", "/var/log/configflow-agent.log"} {
				if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
					logger.Warnf("Warning: failed to remove %s: %v", path, err)
				}
			}
			for _, path := range []string{"/opt/configflow-agent", "/usr/local/bin/.configflow-updates", deploymentRoot(cfg)} {
				if err := os.RemoveAll(path); err != nil {
					logger.Warnf("Warning: failed to remove %s: %v", path, err)
				}
			}
			if initSystem == svc.ContainerManager {
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				defer cancel()
				for _, program := range []string{cfg.ServiceName, "agent-" + cfg.ServiceName} {
					logger.Infof("Stopping container program %s", program)
					if err := containerServices.Stop(ctx, program); err != nil {
						logger.Warnf("Warning: failed to stop %s: %v", program, err)
					}
				}
			}
		}()
	}
}

// Hold the journal lock until shutdown so a concurrent apply cannot recreate
// routes between the successful removal and deletion of the Agent directory.
func prepareUninstallReturnRouting(cfg *Config) (func(), error) {
	unlock, err := lockReturnJournal(cfg)
	if err != nil {
		return nil, err
	}
	if _, err := removeReturnRoutingLocked(cfg); err != nil {
		unlock()
		return nil, fmt.Errorf("回程路由撤销失败，已停止卸载并保留归属记录：%w", err)
	}
	return unlock, nil
}

func standaloneUninstallScript(manager string) string {
	const remove = "rm -f -- /usr/local/bin/configflow-agent /var/log/configflow-agent.log\nrm -rf -- /usr/local/bin/.configflow-updates /opt/configflow-agent\n"
	if manager == "systemd" {
		return "set -e\nsystemctl disable configflow-agent\nsystemctl stop configflow-agent\nrm -f -- /etc/systemd/system/configflow-agent.service\nsystemctl daemon-reload\n" + remove
	}
	return "set -e\nif [ -e /etc/runlevels/default/configflow-agent ] || [ -L /etc/runlevels/default/configflow-agent ]; then rc-update del configflow-agent default; fi\nrc-service configflow-agent stop\nrm -f -- /etc/init.d/configflow-agent\nrc-update -u\n" + remove
}

// detectInitSystem 检测系统使用的 init 系统
func detectInitSystem() string {
	// Docker 镜像（s6 管理 Agent 与核心）
	if svc.InImage() {
		return svc.ContainerManager
	}

	// 检查 systemctl 是否存在
	if _, err := exec.LookPath("systemctl"); err == nil {
		return "systemd"
	}

	// 检查 rc-service 是否存在
	if _, err := exec.LookPath("rc-service"); err == nil {
		return "openrc"
	}

	return "unknown"
}
