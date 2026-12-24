package jenkins

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultTimeout      = 15 * time.Second
	maxConsoleChunkSize = 256 * 1024 // 256 KB 单次日志上限保护内存
	maxAPIResponseSize  = 8 * 1024 * 1024
)

// Client 封装标准库 Jenkins REST API 访问（支持 CSRF Crumb、TLS 跳过校验与安全错误脱敏）
type Client struct {
	stdClient      *http.Client
	insecureClient *http.Client
}

func NewClient() *Client {
	return &Client{
		stdClient: &http.Client{
			Timeout: defaultTimeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		insecureClient: &http.Client{
			Timeout: defaultTimeout,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // 用户显式开启自签名证书跳过校验
			},
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c *Client) httpClient(insecure bool) *http.Client {
	if insecure {
		return c.insecureClient
	}
	return c.stdClient
}

type ConnectionTestResult struct {
	OK              bool   `json:"ok"`
	Version         string `json:"version"`
	Mode            string `json:"mode"`
	NodeDescription string `json:"nodeDescription"`
	NumExecutors    int    `json:"numExecutors"`
	ViewsCount      int    `json:"viewsCount"`
	LatencyMs       int64  `json:"latencyMs"`
}

type ViewSummary struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Active bool   `json:"active"`
}

type BuildSummary struct {
	Number            int    `json:"number"`
	URL               string `json:"url"`
	Result            string `json:"result"` // SUCCESS | FAILURE | UNSTABLE | ABORTED | ""
	Building          bool   `json:"building"`
	Timestamp         int64  `json:"timestamp"`
	Duration          int64  `json:"duration"`
	EstimatedDuration int64  `json:"estimatedDuration"`
	DisplayName       string `json:"displayName,omitempty"`
}

type JobParameter struct {
	Name         string   `json:"name"`
	Type         string   `json:"type"` // string | boolean | choice | password | text
	Description  string   `json:"description,omitempty"`
	DefaultValue string   `json:"defaultValue,omitempty"`
	Choices      []string `json:"choices,omitempty"`
}

type JobItem struct {
	Name                string         `json:"name"`
	FullName            string         `json:"fullName"`
	URL                 string         `json:"url"`
	Color               string         `json:"color"`
	Status              string         `json:"status"` // success | failed | unstable | building | aborted | disabled | notbuilt
	Building            bool           `json:"building"`
	InQueue             bool           `json:"inQueue"`
	Buildable           bool           `json:"buildable"`
	HealthScore         int            `json:"healthScore"`
	HealthDesc          string         `json:"healthDesc,omitempty"`
	LastBuild           *BuildSummary  `json:"lastBuild,omitempty"`
	LastSuccessfulBuild *BuildSummary  `json:"lastSuccessfulBuild,omitempty"`
	LastFailedBuild     *BuildSummary  `json:"lastFailedBuild,omitempty"`
	HasParameters       bool           `json:"hasParameters"`
	Parameters          []JobParameter `json:"parameters,omitempty"`
}

type QueueItem struct {
	ID           int64  `json:"id"`
	TaskName     string `json:"taskName"`
	TaskURL      string `json:"taskUrl,omitempty"`
	InQueueSince int64  `json:"inQueueSince"`
	Why          string `json:"why,omitempty"`
	Stuck        bool   `json:"stuck"`
	Blocked      bool   `json:"blocked"`
}

type RunningExecutorItem struct {
	ComputerName      string `json:"computerName"`
	ExecutorNumber    int    `json:"executorNumber"`
	JobName           string `json:"jobName"`
	FullDisplayName   string `json:"fullDisplayName"`
	BuildNumber       int    `json:"buildNumber"`
	Progress          int    `json:"progress"`
	Timestamp         int64  `json:"timestamp"`
	EstimatedDuration int64  `json:"estimatedDuration"`
	URL               string `json:"url"`
}

type ExecutorSummary struct {
	BusyExecutors  int                   `json:"busyExecutors"`
	TotalExecutors int                   `json:"totalExecutors"`
	Running        []RunningExecutorItem `json:"running"`
}

type OverviewResponse struct {
	InstanceID   string          `json:"instanceId"`
	InstanceName string          `json:"instanceName"`
	Version      string          `json:"version"`
	ActiveView   string          `json:"activeView"`
	Views        []ViewSummary   `json:"views"`
	Jobs         []JobItem       `json:"jobs"`
	Queue        []QueueItem     `json:"queue"`
	Executors    ExecutorSummary `json:"executors"`
	CollectedAt  string          `json:"collectedAt"`
	Warnings     []string        `json:"warnings,omitempty"`
}

type JobDetailResponse struct {
	Name        string         `json:"name"`
	FullName    string         `json:"fullName"`
	URL         string         `json:"url"`
	Description string         `json:"description,omitempty"`
	Color       string         `json:"color"`
	Status      string         `json:"status"`
	Buildable   bool           `json:"buildable"`
	InQueue     bool           `json:"inQueue"`
	Parameters  []JobParameter `json:"parameters"`
	Builds      []BuildSummary `json:"builds"`
}

type ConsoleChunkResponse struct {
	Text      string `json:"text"`
	NextStart int64  `json:"nextStart"`
	HasMore   bool   `json:"hasMore"`
	Truncated bool   `json:"truncated,omitempty"`
}

type crumbHeader struct {
	Field string
	Value string
}

func (c *Client) doRequest(ctx context.Context, inst JenkinsInstance, method, pathWithQuery string, body io.Reader, contentType string, crumb *crumbHeader) (*http.Response, error) {
	baseURL, err := NormalizeAndValidateURL(inst.URL)
	if err != nil {
		return nil, err
	}
	target := baseURL + pathWithQuery
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, fmt.Errorf("构造 Jenkins 请求失败: %w", err)
	}
	if inst.Username != "" || inst.APIToken != "" {
		req.SetBasicAuth(inst.Username, inst.APIToken)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json, text/plain;q=0.9, */*;q=0.5")
	if crumb != nil && crumb.Field != "" && crumb.Value != "" {
		req.Header.Set(crumb.Field, crumb.Value)
	}
	resp, err := c.httpClient(inst.InsecureSkipVerify).Do(req)
	if err != nil {
		return nil, sanitizeError(err, inst.APIToken)
	}
	return resp, nil
}

func sanitizeError(err error, secret string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if secret != "" {
		msg = strings.ReplaceAll(msg, secret, "******")
	}
	return errors.New(msg)
}

func readJSONResponse(resp *http.Response, out any, secret string) error {
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("Jenkins 认证或权限校验失败 (HTTP %d)，请检查用户名与 API Token", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("Jenkins 接口或资源不存在 (HTTP 404)")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		msg := strings.TrimSpace(string(raw))
		if secret != "" {
			msg = strings.ReplaceAll(msg, secret, "******")
		}
		if msg != "" {
			return fmt.Errorf("Jenkins 返回异常状态 HTTP %d: %s", resp.StatusCode, msg)
		}
		return fmt.Errorf("Jenkins 返回异常状态 HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIResponseSize))
	if err != nil {
		return sanitizeError(err, secret)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("解析 Jenkins JSON 响应失败: %w", err)
	}
	return nil
}

func (c *Client) fetchCrumb(ctx context.Context, inst JenkinsInstance) (*crumbHeader, error) {
	resp, err := c.doRequest(ctx, inst, http.MethodGet, "/crumbIssuer/api/json", nil, "", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		// 未启用 CSRF 保护的老版本 Jenkins
		return nil, nil
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("获取 Jenkins CSRF Crumb 失败 (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil
	}
	var payload struct {
		CrumbRequestField string `json:"crumbRequestField"`
		Crumb             string `json:"crumb"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&payload); err != nil {
		return nil, nil
	}
	if payload.CrumbRequestField == "" || payload.Crumb == "" {
		return nil, nil
	}
	return &crumbHeader{Field: payload.CrumbRequestField, Value: payload.Crumb}, nil
}

// buildJobAPIPath 将 "folder/sub/job" 转换为 "/job/folder/job/sub/job/job"
func buildJobAPIPath(jobFullName string) (string, error) {
	clean := strings.Trim(strings.TrimSpace(jobFullName), "/")
	if clean == "" {
		return "", errors.New("任务名称不能为空")
	}
	parts := strings.Split(clean, "/")
	var b strings.Builder
	for _, p := range parts {
		seg := strings.TrimSpace(p)
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("非法的 Jenkins 任务路径: %q", jobFullName)
		}
		b.WriteString("/job/")
		b.WriteString(url.PathEscape(seg))
	}
	return b.String(), nil
}

func mapColorToStatus(color string) (status string, building bool) {
	lc := strings.ToLower(strings.TrimSpace(color))
	if strings.HasSuffix(lc, "_anime") {
		return "building", true
	}
	switch {
	case strings.HasPrefix(lc, "blue"):
		return "success", false
	case strings.HasPrefix(lc, "red"):
		return "failed", false
	case strings.HasPrefix(lc, "yellow"):
		return "unstable", false
	case strings.HasPrefix(lc, "aborted"):
		return "aborted", false
	case strings.HasPrefix(lc, "disabled"):
		return "disabled", false
	default:
		return "notbuilt", false
	}
}

type rawHealthReport struct {
	Score       int    `json:"score"`
	Description string `json:"description"`
}

type rawBuild struct {
	Number            int    `json:"number"`
	URL               string `json:"url"`
	Result            string `json:"result"`
	Building          bool   `json:"building"`
	Timestamp         int64  `json:"timestamp"`
	Duration          int64  `json:"duration"`
	EstimatedDuration int64  `json:"estimatedDuration"`
	DisplayName       string `json:"displayName"`
}

func (rb *rawBuild) toSummary() *BuildSummary {
	if rb == nil || rb.Number <= 0 {
		return nil
	}
	return &BuildSummary{
		Number:            rb.Number,
		URL:               rb.URL,
		Result:            rb.Result,
		Building:          rb.Building,
		Timestamp:         rb.Timestamp,
		Duration:          rb.Duration,
		EstimatedDuration: rb.EstimatedDuration,
		DisplayName:       rb.DisplayName,
	}
}

type rawParamDef struct {
	Name                  string   `json:"name"`
	Type                  string   `json:"type"`
	Description           string   `json:"description"`
	Choices               []string `json:"choices"`
	DefaultParameterValue *struct {
		Value any `json:"value"`
	} `json:"defaultParameterValue"`
}

type rawJobProperty struct {
	ParameterDefinitions []rawParamDef `json:"parameterDefinitions"`
}

func parseJobParameters(props []rawJobProperty) []JobParameter {
	params := make([]JobParameter, 0)
	for _, prop := range props {
		for _, def := range prop.ParameterDefinitions {
			name := strings.TrimSpace(def.Name)
			if name == "" {
				continue
			}
			typ := "string"
			lt := strings.ToLower(def.Type)
			switch {
			case strings.Contains(lt, "boolean"):
				typ = "boolean"
			case strings.Contains(lt, "choice"):
				typ = "choice"
			case strings.Contains(lt, "password"):
				typ = "password"
			case strings.Contains(lt, "text"):
				typ = "text"
			}
			defVal := ""
			if def.DefaultParameterValue != nil && def.DefaultParameterValue.Value != nil {
				defVal = fmt.Sprint(def.DefaultParameterValue.Value)
			}
			params = append(params, JobParameter{
				Name:         name,
				Type:         typ,
				Description:  strings.TrimSpace(def.Description),
				DefaultValue: defVal,
				Choices:      def.Choices,
			})
		}
	}
	return params
}

// TestConnection 校验 Jenkins 连接与凭据，并返回服务端版本和执行器概览
func (c *Client) TestConnection(ctx context.Context, inst JenkinsInstance) (*ConnectionTestResult, error) {
	start := time.Now()
	resp, err := c.doRequest(ctx, inst, http.MethodGet, "/api/json?tree=mode,nodeDescription,numExecutors,views[name]", nil, "", nil)
	if err != nil {
		return nil, err
	}
	ver := resp.Header.Get("X-Jenkins")
	var payload struct {
		Mode            string `json:"mode"`
		NodeDescription string `json:"nodeDescription"`
		NumExecutors    int    `json:"numExecutors"`
		Views           []struct {
			Name string `json:"name"`
		} `json:"views"`
	}
	if err := readJSONResponse(resp, &payload, inst.APIToken); err != nil {
		return nil, err
	}
	return &ConnectionTestResult{
		OK:              true,
		Version:         ver,
		Mode:            payload.Mode,
		NodeDescription: payload.NodeDescription,
		NumExecutors:    payload.NumExecutors,
		ViewsCount:      len(payload.Views),
		LatencyMs:       time.Since(start).Milliseconds(),
	}, nil
}

const jobTreeFields = "name,fullName,url,color,buildable,inQueue,healthReport[score,description],lastBuild[number,url,result,building,timestamp,duration,estimatedDuration,displayName],lastSuccessfulBuild[number,url,result,timestamp,duration],lastFailedBuild[number,url,result,timestamp,duration],property[parameterDefinitions[name,type,description,choices,defaultParameterValue[value]]]"

// GetOverview 并发获取视图标签、任务列表、构建队列及执行器运行状态
func (c *Client) GetOverview(ctx context.Context, inst JenkinsInstance, viewName string) (*OverviewResponse, error) {
	activeView := strings.TrimSpace(viewName)
	if activeView == "" {
		activeView = "all"
	}

	out := &OverviewResponse{
		InstanceID:   inst.ID,
		InstanceName: inst.Name,
		ActiveView:   activeView,
		Views:        make([]ViewSummary, 0),
		Jobs:         make([]JobItem, 0),
		Queue:        make([]QueueItem, 0),
		Executors:    ExecutorSummary{Running: make([]RunningExecutorItem, 0)},
		CollectedAt:  time.Now().Format(time.RFC3339),
	}

	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		mainErr   error
		viewsList []ViewSummary
		verHeader string
	)

	// 1. 拉取根视图清单（确保切换特定 view 时仍展示全部顶部视图标签）
	wg.Add(1)
	go func() {
		defer wg.Done()
		resp, err := c.doRequest(ctx, inst, http.MethodGet, "/api/json?tree=views[name,url]", nil, "", nil)
		if err != nil {
			mu.Lock()
			out.Warnings = append(out.Warnings, "获取视图列表失败: "+err.Error())
			mu.Unlock()
			return
		}
		v := resp.Header.Get("X-Jenkins")
		var payload struct {
			Views []struct {
				Name string `json:"name"`
				URL  string `json:"url"`
			} `json:"views"`
		}
		if err := readJSONResponse(resp, &payload, inst.APIToken); err != nil {
			mu.Lock()
			out.Warnings = append(out.Warnings, "解析视图列表失败: "+err.Error())
			mu.Unlock()
			return
		}
		list := make([]ViewSummary, 0, len(payload.Views))
		for _, item := range payload.Views {
			list = append(list, ViewSummary{
				Name:   item.Name,
				URL:    item.URL,
				Active: item.Name == activeView,
			})
		}
		mu.Lock()
		viewsList = list
		if v != "" && verHeader == "" {
			verHeader = v
		}
		mu.Unlock()
	}()

	// 2. 拉取当前视图任务清单
	wg.Add(1)
	go func() {
		defer wg.Done()
		jobPath := "/api/json?tree=jobs[" + jobTreeFields + "]"
		if activeView != "all" {
			jobPath = "/view/" + url.PathEscape(activeView) + "/api/json?tree=name,jobs[" + jobTreeFields + "]"
		}
		resp, err := c.doRequest(ctx, inst, http.MethodGet, jobPath, nil, "", nil)
		if err != nil {
			mu.Lock()
			mainErr = err
			mu.Unlock()
			return
		}
		v := resp.Header.Get("X-Jenkins")
		var payload struct {
			Jobs []struct {
				Name                string            `json:"name"`
				FullName            string            `json:"fullName"`
				URL                 string            `json:"url"`
				Color               string            `json:"color"`
				Buildable           bool              `json:"buildable"`
				InQueue             bool              `json:"inQueue"`
				HealthReport        []rawHealthReport `json:"healthReport"`
				LastBuild           *rawBuild         `json:"lastBuild"`
				LastSuccessfulBuild *rawBuild         `json:"lastSuccessfulBuild"`
				LastFailedBuild     *rawBuild         `json:"lastFailedBuild"`
				Property            []rawJobProperty  `json:"property"`
			} `json:"jobs"`
		}
		if err := readJSONResponse(resp, &payload, inst.APIToken); err != nil {
			mu.Lock()
			mainErr = err
			mu.Unlock()
			return
		}
		jobs := make([]JobItem, 0, len(payload.Jobs))
		for _, rj := range payload.Jobs {
			status, building := mapColorToStatus(rj.Color)
			if rj.LastBuild != nil && rj.LastBuild.Building {
				building = true
				status = "building"
			}
			fullName := rj.FullName
			if fullName == "" {
				fullName = rj.Name
			}
			score := 100
			healthDesc := ""
			if len(rj.HealthReport) > 0 {
				score = rj.HealthReport[0].Score
				healthDesc = rj.HealthReport[0].Description
			}
			params := parseJobParameters(rj.Property)
			jobs = append(jobs, JobItem{
				Name:                rj.Name,
				FullName:            fullName,
				URL:                 rj.URL,
				Color:               rj.Color,
				Status:              status,
				Building:            building,
				InQueue:             rj.InQueue,
				Buildable:           rj.Buildable,
				HealthScore:         score,
				HealthDesc:          healthDesc,
				LastBuild:           rj.LastBuild.toSummary(),
				LastSuccessfulBuild: rj.LastSuccessfulBuild.toSummary(),
				LastFailedBuild:     rj.LastFailedBuild.toSummary(),
				HasParameters:       len(params) > 0,
				Parameters:          params,
			})
		}
		mu.Lock()
		out.Jobs = jobs
		if v != "" {
			verHeader = v
		}
		mu.Unlock()
	}()

	// 3. 拉取构建队列
	wg.Add(1)
	go func() {
		defer wg.Done()
		resp, err := c.doRequest(ctx, inst, http.MethodGet, "/queue/api/json?tree=items[id,inQueueSince,why,stuck,blocked,task[name,url]]", nil, "", nil)
		if err != nil {
			mu.Lock()
			out.Warnings = append(out.Warnings, "获取构建队列失败: "+err.Error())
			mu.Unlock()
			return
		}
		var payload struct {
			Items []struct {
				ID           int64  `json:"id"`
				InQueueSince int64  `json:"inQueueSince"`
				Why          string `json:"why"`
				Stuck        bool   `json:"stuck"`
				Blocked      bool   `json:"blocked"`
				Task         struct {
					Name string `json:"name"`
					URL  string `json:"url"`
				} `json:"task"`
			} `json:"items"`
		}
		if err := readJSONResponse(resp, &payload, inst.APIToken); err != nil {
			mu.Lock()
			out.Warnings = append(out.Warnings, "解析构建队列失败: "+err.Error())
			mu.Unlock()
			return
		}
		items := make([]QueueItem, 0, len(payload.Items))
		for _, it := range payload.Items {
			items = append(items, QueueItem{
				ID:           it.ID,
				TaskName:     it.Task.Name,
				TaskURL:      it.Task.URL,
				InQueueSince: it.InQueueSince,
				Why:          it.Why,
				Stuck:        it.Stuck,
				Blocked:      it.Blocked,
			})
		}
		mu.Lock()
		out.Queue = items
		mu.Unlock()
	}()

	// 4. 拉取执行器与正在运行构建
	wg.Add(1)
	go func() {
		defer wg.Done()
		qPath := "/computer/api/json?tree=busyExecutors,totalExecutors,computer[displayName,executors[number,progress,currentExecutable[number,url,fullDisplayName,timestamp,estimatedDuration]]]"
		resp, err := c.doRequest(ctx, inst, http.MethodGet, qPath, nil, "", nil)
		if err != nil {
			mu.Lock()
			out.Warnings = append(out.Warnings, "获取执行器状态失败: "+err.Error())
			mu.Unlock()
			return
		}
		var payload struct {
			BusyExecutors  int `json:"busyExecutors"`
			TotalExecutors int `json:"totalExecutors"`
			Computer       []struct {
				DisplayName string `json:"displayName"`
				Executors   []struct {
					Number            int `json:"number"`
					Progress          int `json:"progress"`
					CurrentExecutable *struct {
						Number            int    `json:"number"`
						URL               string `json:"url"`
						FullDisplayName   string `json:"fullDisplayName"`
						Timestamp         int64  `json:"timestamp"`
						EstimatedDuration int64  `json:"estimatedDuration"`
					} `json:"currentExecutable"`
				} `json:"executors"`
			} `json:"computer"`
		}
		if err := readJSONResponse(resp, &payload, inst.APIToken); err != nil {
			mu.Lock()
			out.Warnings = append(out.Warnings, "解析执行器状态失败: "+err.Error())
			mu.Unlock()
			return
		}
		running := make([]RunningExecutorItem, 0)
		for _, comp := range payload.Computer {
			for _, ex := range comp.Executors {
				if ex.CurrentExecutable == nil || ex.CurrentExecutable.Number <= 0 {
					continue
				}
				jobName := extractJobNameFromExecutableURL(ex.CurrentExecutable.URL, ex.CurrentExecutable.FullDisplayName)
				running = append(running, RunningExecutorItem{
					ComputerName:      comp.DisplayName,
					ExecutorNumber:    ex.Number,
					JobName:           jobName,
					FullDisplayName:   ex.CurrentExecutable.FullDisplayName,
					BuildNumber:       ex.CurrentExecutable.Number,
					Progress:          ex.Progress,
					Timestamp:         ex.CurrentExecutable.Timestamp,
					EstimatedDuration: ex.CurrentExecutable.EstimatedDuration,
					URL:               ex.CurrentExecutable.URL,
				})
			}
		}
		mu.Lock()
		out.Executors = ExecutorSummary{
			BusyExecutors:  payload.BusyExecutors,
			TotalExecutors: payload.TotalExecutors,
			Running:        running,
		}
		mu.Unlock()
	}()

	wg.Wait()
	if mainErr != nil {
		return nil, mainErr
	}
	out.Version = verHeader
	out.Views = viewsList
	return out, nil
}

func extractJobNameFromExecutableURL(rawURL, fallback string) string {
	if rawURL != "" {
		if parsed, err := url.Parse(rawURL); err == nil {
			parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
			var names []string
			for i := 0; i+1 < len(parts); i++ {
				if parts[i] == "job" {
					decoded, decErr := url.PathUnescape(parts[i+1])
					if decErr == nil {
						names = append(names, decoded)
					} else {
						names = append(names, parts[i+1])
					}
					i++
				}
			}
			if len(names) > 0 {
				return strings.Join(names, "/")
			}
		}
	}
	if idx := strings.LastIndex(fallback, " #"); idx > 0 {
		return strings.TrimSpace(fallback[:idx])
	}
	return fallback
}

// GetJobDetail 获取单个任务的参数定义与最近 20 条构建历史
func (c *Client) GetJobDetail(ctx context.Context, inst JenkinsInstance, jobFullName string) (*JobDetailResponse, error) {
	jobPath, err := buildJobAPIPath(jobFullName)
	if err != nil {
		return nil, err
	}
	tree := "name,fullName,url,description,color,buildable,inQueue,property[parameterDefinitions[name,type,description,choices,defaultParameterValue[value]]],builds[number,url,result,building,timestamp,duration,estimatedDuration,displayName]{0,20}"
	resp, err := c.doRequest(ctx, inst, http.MethodGet, jobPath+"/api/json?tree="+tree, nil, "", nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Name        string           `json:"name"`
		FullName    string           `json:"fullName"`
		URL         string           `json:"url"`
		Description string           `json:"description"`
		Color       string           `json:"color"`
		Buildable   bool             `json:"buildable"`
		InQueue     bool             `json:"inQueue"`
		Property    []rawJobProperty `json:"property"`
		Builds      []rawBuild       `json:"builds"`
	}
	if err := readJSONResponse(resp, &payload, inst.APIToken); err != nil {
		return nil, err
	}
	status, _ := mapColorToStatus(payload.Color)
	builds := make([]BuildSummary, 0, len(payload.Builds))
	for i := range payload.Builds {
		if s := payload.Builds[i].toSummary(); s != nil {
			builds = append(builds, *s)
		}
	}
	fullName := payload.FullName
	if fullName == "" {
		fullName = jobFullName
	}
	return &JobDetailResponse{
		Name:        payload.Name,
		FullName:    fullName,
		URL:         payload.URL,
		Description: payload.Description,
		Color:       payload.Color,
		Status:      status,
		Buildable:   payload.Buildable,
		InQueue:     payload.InQueue,
		Parameters:  parseJobParameters(payload.Property),
		Builds:      builds,
	}, nil
}

// TriggerBuild 触发任务构建（无参调 /build，有参调 /buildWithParameters，自动获取 Crumb）
func (c *Client) TriggerBuild(ctx context.Context, inst JenkinsInstance, jobFullName string, params map[string]string) (string, error) {
	jobPath, err := buildJobAPIPath(jobFullName)
	if err != nil {
		return "", err
	}
	crumb, err := c.fetchCrumb(ctx, inst)
	if err != nil {
		return "", err
	}
	var (
		endpoint    string
		bodyReader  io.Reader
		contentType string
	)
	if len(params) > 0 {
		form := url.Values{}
		for k, v := range params {
			form.Set(k, v)
		}
		endpoint = jobPath + "/buildWithParameters"
		bodyReader = strings.NewReader(form.Encode())
		contentType = "application/x-www-form-urlencoded"
	} else {
		endpoint = jobPath + "/build"
	}
	resp, err := c.doRequest(ctx, inst, http.MethodPost, endpoint, bodyReader, contentType, crumb)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return "", fmt.Errorf("触发 Jenkins 构建失败 (HTTP %d)", resp.StatusCode)
	}
	return resp.Header.Get("Location"), nil
}

// StopBuild 中止指定构建
func (c *Client) StopBuild(ctx context.Context, inst JenkinsInstance, jobFullName string, buildNumber int) error {
	if buildNumber <= 0 {
		return errors.New("构建编号无效")
	}
	jobPath, err := buildJobAPIPath(jobFullName)
	if err != nil {
		return err
	}
	crumb, err := c.fetchCrumb(ctx, inst)
	if err != nil {
		return err
	}
	resp, err := c.doRequest(ctx, inst, http.MethodPost, fmt.Sprintf("%s/%d/stop", jobPath, buildNumber), nil, "", crumb)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return fmt.Errorf("中止 Jenkins 构建失败 (HTTP %d)", resp.StatusCode)
	}
	return nil
}

// CancelQueueItem 取消构建队列中的任务
func (c *Client) CancelQueueItem(ctx context.Context, inst JenkinsInstance, queueID int64) error {
	if queueID <= 0 {
		return errors.New("队列任务 ID 无效")
	}
	crumb, err := c.fetchCrumb(ctx, inst)
	if err != nil {
		return err
	}
	resp, err := c.doRequest(ctx, inst, http.MethodPost, fmt.Sprintf("/queue/cancelItem?id=%d", queueID), nil, "", crumb)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return fmt.Errorf("取消 Jenkins 排队任务失败 (HTTP %d)", resp.StatusCode)
	}
	return nil
}

// GetBuildConsole 增量拉取构建控制台日志（单次上限 256 KB）
func (c *Client) GetBuildConsole(ctx context.Context, inst JenkinsInstance, jobFullName string, buildNumber int, start int64) (*ConsoleChunkResponse, error) {
	if buildNumber <= 0 {
		return nil, errors.New("构建编号无效")
	}
	if start < 0 {
		start = 0
	}
	jobPath, err := buildJobAPIPath(jobFullName)
	if err != nil {
		return nil, err
	}
	endpoint := fmt.Sprintf("%s/%d/logText/progressiveText?start=%d", jobPath, buildNumber, start)
	resp, err := c.doRequest(ctx, inst, http.MethodGet, endpoint, nil, "", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("无权读取 Jenkins 控制台日志 (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("未找到对应构建日志 (HTTP 404)")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("读取 Jenkins 控制台日志失败 (HTTP %d)", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxConsoleChunkSize+1))
	if err != nil {
		return nil, sanitizeError(err, inst.APIToken)
	}
	truncated := false
	if len(data) > maxConsoleChunkSize {
		data = data[:maxConsoleChunkSize]
		truncated = true
	}
	nextStart := start + int64(len(data))
	if !truncated {
		if hdr := strings.TrimSpace(resp.Header.Get("X-Text-Size")); hdr != "" {
			if parsed, convErr := strconv.ParseInt(hdr, 10, 64); convErr == nil && parsed >= start {
				nextStart = parsed
			}
		}
	}
	hasMore := strings.EqualFold(strings.TrimSpace(resp.Header.Get("X-More-Data")), "true")
	return &ConsoleChunkResponse{
		Text:      string(data),
		NextStart: nextStart,
		HasMore:   hasMore,
		Truncated: truncated,
	}, nil
}
