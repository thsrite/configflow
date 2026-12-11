package main

import (
	"agent/routes"
	"agent/upgrade"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const AgentVersion = upgrade.Version

// 全局监控数据收集器
var metricsCollector *MetricsCollector

// 初始化监控收集器
func init() {
	metricsCollector = NewMetricsCollector()
}

type RegisterRequest struct {
	Name              string `json:"name"`
	Host              string `json:"host"`
	Port              int    `json:"port"`
	ServiceType       string `json:"service_type"`
	DeploymentMethod  string `json:"deployment_method"`
	Version           string `json:"version"`
	InstallationID    string `json:"installation_id,omitempty"`
	InstallationToken string `json:"installation_token,omitempty"`
	RegistrationToken string `json:"registration_token,omitempty"`
	RegistrationKey   string `json:"registration_key,omitempty"`
}

type RegisterResponse struct {
	Success bool   `json:"success"`
	ID      string `json:"id"`
	Token   string `json:"token"`
}

type HeartbeatRequest struct {
	Version string `json:"version"`
	// The address the server should use for this Agent; sent only to servers
	// that announced they read it.
	Host          string         `json:"host,omitempty"`
	ServiceStatus string         `json:"service_status"`
	SystemMetrics *SystemMetrics `json:"system_metrics,omitempty"`
}

// sendRegisterRequest 发送注册请求到服务器
func (c *Config) sendRegisterRequest(reqBody RegisterRequest) (*RegisterResponse, error) {
	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		logger.Errorf("Failed to marshal register request: %v", err)
		return nil, fmt.Errorf("failed to marshal register request: %w", err)
	}

	logger.Infof("Register request prepared (body length: %d)", len(jsonData))

	registerURL := fmt.Sprintf("%s/api/agents/register", c.ServerURL)
	logger.Infof("Sending register request to: %s", redactURLForLog(registerURL))
	req, err := http.NewRequest(http.MethodPost, registerURL, bytes.NewBuffer(jsonData))
	if err != nil {
		logger.Errorf("Failed to create register request for %s", redactURLForLog(registerURL))
		return nil, safeURLFailure("failed to create register request for", registerURL, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		logger.Errorf("Failed to send register request to %s", redactURLForLog(registerURL))
		return nil, safeURLFailure("failed to send register request to", registerURL, err)
	}
	defer resp.Body.Close()

	logger.Infof("Register request response status: %d", resp.StatusCode)

	if resp.StatusCode != http.StatusOK {
		// The server says why (for example another Agent's settings exclude this
		// one); without it the service log only shows an endless retry.
		reason := registerRejection(resp.Body)
		logger.Infof("Register request failed with status code: %d%s", resp.StatusCode, reason)
		return nil, fmt.Errorf("register request failed with status code: %d%s", resp.StatusCode, reason)
	}

	var regResp RegisterResponse
	if err := json.NewDecoder(resp.Body).Decode(&regResp); err != nil {
		logger.Errorf("Failed to decode register response: %v", err)
		return nil, fmt.Errorf("failed to decode register response: %w", err)
	}

	logger.Infof("Register response: success=%t, id=%s", regResp.Success, regResp.ID)
	return &regResp, nil
}

// handleRegisterResponse 处理注册响应
func (c *Config) handleRegisterResponse(regResp *RegisterResponse) error {
	if !regResp.Success {
		logger.Infof("Registration failed: server returned success=false")
		return fmt.Errorf("registration failed: server returned success=false")
	}

	if regResp.ID == "" || (regResp.Token == "" && c.Token == "") {
		return fmt.Errorf("registration response is missing Agent credentials")
	}
	previousID, previousToken := c.AgentID, c.Token
	previousRegistrationToken, previousRegistrationKey := c.RegistrationToken, c.RegistrationKey
	previousInstallationID, previousInstallationToken := c.InstallationID, c.InstallationToken

	logger.Infof("Registration successful! Agent ID: %s", regResp.ID)
	c.AgentID = regResp.ID
	if regResp.Token != "" {
		c.Token = regResp.Token
	}

	// Enrollment uses the durable Agent credential from here on. Never let an
	// expired one-time installation capability block a later re-registration.
	c.InstallationID = ""
	c.InstallationToken = ""
	c.RegistrationToken, c.RegistrationKey = "", ""

	logger.Infof("Saving configuration...")
	if err := c.Save(); err != nil {
		c.AgentID, c.Token = previousID, previousToken
		c.RegistrationToken, c.RegistrationKey = previousRegistrationToken, previousRegistrationKey
		c.InstallationID, c.InstallationToken = previousInstallationID, previousInstallationToken
		logger.Errorf("Failed to save configuration: %v", err)
		return fmt.Errorf("failed to save configuration: %w", err)
	}

	logger.Infof("Configuration saved successfully")
	return nil
}

// RegisterAgent 向中央服务器注册 agent
func (c *Config) RegisterAgent() error {
	logger.Info("Agent not registered. Attempting to register...")

	// 优先使用配置中的 AgentIP（本机已没有这个地址时改为自动检测）
	hostIP := c.effectiveAgentIP()
	if hostIP == "" {
		localIP, err := getLocalIP(routes.OxiDNSHAVirtualIPs(&routes.Config{AgentConfigFile: c.filePath, ServiceType: c.ServiceType, NativeAIO: c.NativeAIO})...)
		if err != nil {
			// A wildcard listener is not an address the server can connect to.
			// Empty Host lets the server use the registration request's source IP.
			localIP = ""
			if fallback := net.ParseIP(strings.TrimSpace(c.AgentHost)); fallback != nil && fallback.IsGlobalUnicast() && !fallback.IsLoopback() {
				localIP = fallback.String()
			}
			logger.Warnf("Warning: could not get local IP: %v. Using registration fallback %q (empty means request source IP).", err, localIP)
		}
		hostIP = localIP
	}

	logger.Infof("Registering agent with name: %s, host: %s, port: %d, service_type: %s",
		c.AgentName, hostIP, c.AgentPort, c.ServiceType)

	reqBody := RegisterRequest{
		Name:              c.AgentName,
		Host:              hostIP,
		Port:              c.AgentPort,
		ServiceType:       c.ServiceType,
		DeploymentMethod:  c.DeploymentMethod,
		Version:           AgentVersion,
		InstallationID:    c.InstallationID,
		InstallationToken: c.InstallationToken,
		RegistrationToken: c.RegistrationToken, RegistrationKey: c.RegistrationKey,
	}

	// 发送注册请求
	regResp, err := c.sendRegisterRequest(reqBody)
	if err != nil {
		return err
	}

	// 处理注册响应
	if err := c.handleRegisterResponse(regResp); err != nil {
		return err
	}

	return nil
}

// createHeartbeatRequest 创建心跳请求
func (c *Config) createHeartbeatRequest(status string) ([]byte, error) {
	logDebugf("Service status: %s", status)

	reqBody := HeartbeatRequest{
		Version:       AgentVersion,
		ServiceStatus: status,
	}
	if serverReadsHeartbeatHost.Load() {
		reqBody.Host = c.heartbeatHost()
	}

	// 收集系统监控数据（如果启用）
	if c.IsMetricsEnabled() {
		// 使用 defer + recover 确保监控模块的 panic 不会导致整个心跳失败
		func() {
			defer func() {
				if r := recover(); r != nil {
					logger.Errorf("Error: Metrics collection panic recovered: %v (continuing without metrics)", r)
				}
			}()

			metrics, err := metricsCollector.CollectSystemMetrics()
			if err != nil {
				logger.Warnf("Warning: Failed to collect system metrics: %v (continuing without metrics)", err)
				return
			}

			// 验证监控数据的有效性
			if metrics != nil {
				reqBody.SystemMetrics = metrics
				logDebugf("System metrics collected: CPU %.2f%%, Memory %.2f%%, Disk %.2f%%, Network ↑%d B/s ↓%d B/s",
					metrics.CPU.UsagePercent,
					metrics.Memory.UsedPercent,
					metrics.Disk.UsedPercent,
					metrics.Network.SpeedSent,
					metrics.Network.SpeedRecv)
			} else {
				logger.Warnf("Warning: Metrics collection returned nil (continuing without metrics)")
			}
		}()
	} else {
		logger.Infof("System metrics collection is disabled in config")
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		logger.Errorf("Error: Failed to marshal heartbeat request: %v", err)
		return nil, err
	}

	return jsonData, nil
}

func newHeartbeatHTTPClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// Heartbeats are infrequent and may cross a TUN reload. A connection can
	// remain established while no longer delivering responses, especially with
	// HTTP/2. Give each heartbeat its own connection so the next scheduled
	// attempt can recover without restarting the Agent. Do not change the
	// shared transport used by registration and other requests.
	transport.DisableKeepAlives = true
	return &http.Client{Transport: transport, Timeout: 10 * time.Second}
}

var heartbeatHTTPClient = newHeartbeatHTTPClient()

// sendHeartbeatRequest 发送心跳请求到服务器
func (c *Config) sendHeartbeatRequest(jsonData []byte, status string) error {
	heartbeatURL := fmt.Sprintf("%s/api/agents/%s/heartbeat", c.ServerURL, c.AgentID)
	logDebugf("Sending heartbeat to: %s", redactURLForLog(heartbeatURL))

	req, err := http.NewRequest("POST", heartbeatURL, bytes.NewBuffer(jsonData))
	if err != nil {
		logger.Errorf("Error: Failed to create heartbeat request for %s", redactURLForLog(heartbeatURL))
		return safeURLFailure("failed to create heartbeat request for", heartbeatURL, err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)

	client := heartbeatHTTPClient
	resp, err := client.Do(req)
	if err != nil {
		logger.Errorf("Error: Failed to send heartbeat to %s", redactURLForLog(heartbeatURL))
		return safeURLFailure("failed to send heartbeat to", heartbeatURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		var result struct {
			DomainDiscoveryEnabled bool   `json:"domain_discovery_enabled"`
			TrafficHistoryEnabled  bool   `json:"traffic_history_enabled"`
			ReadsHost              bool   `json:"reads_host"`
			ConfirmedHost          string `json:"confirmed_host"`
		}
		// Older servers may return an empty body or omit the optional field.
		// Read the complete, bounded response: a valid JSON prefix alone does
		// not prove that the response finished before the heartbeat deadline.
		const maxResponseBytes = 64 * 1024
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
		if err != nil {
			return safeURLFailure("failed to read heartbeat response from", heartbeatURL, err)
		}
		if len(body) > maxResponseBytes {
			return safeURLFailure("failed to read heartbeat response from", heartbeatURL, errors.New("heartbeat response exceeds size limit"))
		}
		if len(bytes.TrimSpace(body)) != 0 {
			if err := json.Unmarshal(body, &result); err != nil {
				return safeURLFailure("failed to decode heartbeat response from", heartbeatURL, err)
			}
		}
		domainDiscovery.SetEnabled(c, result.DomainDiscoveryEnabled)
		trafficHistory.SetEnabled(c, result.TrafficHistoryEnabled)
		serverReadsHeartbeatHost.Store(result.ReadsHost)
		c.adoptConfirmedHost(result.ConfirmedHost)

		// 心跳成功是常态，仅在服务状态发生变化时记录，避免日志无限累积
		if status != lastReportedStatus {
			logger.Infof("Heartbeat sent successfully (service status: %s -> %s)", lastReportedStatus, status)
			lastReportedStatus = status
		} else {
			logDebugf("Heartbeat sent successfully (service status: %s)", status)
		}
	} else {
		logger.Errorf("Error: Heartbeat failed with status code: %d", resp.StatusCode)
	}

	return nil
}

// SendHeartbeat 发送心跳
func (c *Config) SendHeartbeat() {
	logDebugf("Sending heartbeat...")

	if c.AgentID == "" || c.Token == "" {
		logger.Info("Skipping heartbeat: agent_id or token is empty.")
		return
	}

	// 创建心跳请求
	status := c.managedServiceStatus()
	jsonData, err := c.createHeartbeatRequest(status)
	if err != nil {
		return
	}

	// 发送心跳请求
	if err := c.sendHeartbeatRequest(jsonData, status); err != nil {
		logger.Errorf("Error sending heartbeat: %v", err)
	}
}

// registerRejection returns the server's bounded, single-line refusal message.
func registerRejection(body io.Reader) string {
	data, err := io.ReadAll(io.LimitReader(body, 4096))
	if err != nil {
		return ""
	}
	var payload struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(data, &payload) != nil {
		return ""
	}
	message := strings.Join(strings.Fields(payload.Message), " ")
	if runes := []rune(message); len(runes) > 300 {
		message = string(runes[:300]) + "…"
	}
	if message == "" {
		return ""
	}
	return ": " + message
}
