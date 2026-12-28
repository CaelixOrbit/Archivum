// Package embedding 通过 OpenAI 兼容接口批量生成文本向量。
package embedding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// ErrInputRejected 允许索引任务跳过本次被拒绝的输入，继续处理其他文档。
var ErrInputRejected = errors.New("向量服务拒绝输入")

type Config struct {
	BaseURL    string
	APIKey     string
	Model      string
	Dimensions int
	BatchSize  int
}

type Client struct {
	cfg  Config
	http *http.Client
}

// New 未配置模型时关闭向量化。只在没有指定服务地址时使用本机 Ollama。
func New(cfg Config) *Client {
	cfg.Model = strings.TrimSpace(cfg.Model)
	if cfg.Model == "" || cfg.BatchSize < 0 {
		return nil
	}
	if cfg.BatchSize == 0 {
		cfg.BatchSize = 8
	}
	cfg.BaseURL = strings.TrimSpace(cfg.BaseURL)
	if cfg.BaseURL == "" {
		cfg.BaseURL = "http://localhost:11434/v1"
	}
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || cfg.Dimensions < 0 {
		return nil
	}
	u.Host = strings.ToLower(u.Host)
	cfg.BaseURL = strings.TrimSuffix(strings.TrimRight(u.String(), "/"), "/embeddings")
	return &Client{cfg: cfg, http: &http.Client{
		Timeout: 60 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

func (c *Client) Model() string { return c.cfg.Model }

func (c *Client) BatchSize() int { return c.cfg.BatchSize }

// Key 区分服务地址、模型和请求维度。轮换 API 密钥不影响已有向量。
func (c *Client) Key() string {
	return fmt.Sprintf("%s\n%s\n%d", c.cfg.BaseURL, c.cfg.Model, c.cfg.Dimensions)
}

type request struct {
	Model          string   `json:"model"`
	Input          []string `json:"input"`
	EncodingFormat string   `json:"encoding_format"`
	Dimensions     int      `json:"dimensions,omitempty"`
}

type response struct {
	Data []struct {
		Index     *int      `json:"index"`
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
}

// Embed 按输入顺序返回向量。任意批次失败时不返回部分结果。
func (c *Client) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	result := make([][]float32, 0, len(texts))
	dim := c.cfg.Dimensions
	for batch := range slices.Chunk(texts, c.cfg.BatchSize) {
		resp, err := c.post(ctx, batch)
		if err != nil {
			return nil, err
		}
		if len(resp.Data) != len(batch) {
			return nil, errors.New("向量服务返回的向量数量不匹配")
		}
		ordered := make([][]float32, len(batch))
		for _, item := range resp.Data {
			if item.Index == nil || *item.Index < 0 || *item.Index >= len(batch) || ordered[*item.Index] != nil {
				return nil, errors.New("向量服务返回的序号无效")
			}
			v := item.Embedding
			if dim == 0 {
				dim = len(v)
			}
			if len(v) != dim {
				return nil, errors.New("向量服务返回的维度不一致")
			}
			if !slices.ContainsFunc(v, func(n float32) bool { return n != 0 }) {
				return nil, errors.New("向量服务返回空向量或零向量")
			}
			ordered[*item.Index] = v
		}
		result = append(result, ordered...)
	}
	return result, nil
}

func (c *Client) post(ctx context.Context, batch []string) (response, error) {
	body, err := json.Marshal(request{
		Model: c.cfg.Model, Input: batch, EncodingFormat: "float", Dimensions: c.cfg.Dimensions,
	})
	if err != nil {
		return response{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return response{}, errors.New("无法创建向量服务请求")
	}
	req.Header.Set("Content-Type", "application/json")
	if c.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	}
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return response{}, ctx.Err()
		}
		return response{}, errors.New("向量服务请求失败")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
		return response{}, fmt.Errorf("%w (HTTP %d)", ErrInputRejected, res.StatusCode)
	default:
		return response{}, fmt.Errorf("向量服务返回 HTTP %d", res.StatusCode)
	}
	var data response
	if err := json.NewDecoder(res.Body).Decode(&data); err != nil {
		return response{}, errors.New("无法读取向量服务响应")
	}
	return data, nil
}
