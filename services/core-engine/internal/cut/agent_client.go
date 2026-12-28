package cut

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"huahua-toolbox/core-engine/internal/cutjob"
)

var (
	errCloudOffline = errors.New("连不上花花云端，请检查网络")
	errCloudBroken  = errors.New("和花花云端的连接断开了")
	errAgentTooLong = errors.New("内容超出这个模型能读的长度，整理后仍然放不下")
)

// gatewayError 是网关给出的明确结论。Code 决定剪辑端怎么处理，Msg 直接给用户看。
type gatewayError struct {
	Status    int
	Code, Msg string
}

func (e *gatewayError) Error() string { return e.Msg }

func gatewayCode(err error) string {
	var g *gatewayError
	if errors.As(err, &g) {
		return g.Code
	}
	return ""
}

// agentPost 调用多轮接口。owner 是任务所属账号：换了账号就不能再代它提交。
func (h *AIHub) agentPost(ctx context.Context, owner, path string, in, out any, push func(cutjob.AgentDelta)) error {
	if h.e.cloudLocked() {
		return errMCPOnly
	}
	h.mu.Lock()
	base, tok, user := h.CloudURL, h.CloudTok, h.cloudUser
	h.mu.Unlock()
	if tok == "" {
		return ErrNeedLogin
	}
	if user != nil && user.ID != owner {
		return &gatewayError{Code: "agent_other_account", Msg: "当前登录的不是发起这个任务的账号，请切换回去"}
	}
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+gwPrefix+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := h.cloudClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errCloudOffline
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrNeedLogin
	}
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		var v struct {
			Code  string `json:"code"`
			Error any    `json:"error"`
		}
		_ = json.Unmarshal(b, &v)
		if resp.StatusCode == http.StatusNotFound {
			return &gatewayError{Status: 404, Code: "agent_unavailable", Msg: "花花云端还没有开放会看画面的 Agent，请联系站长更新服务"}
		}
		return &gatewayError{Status: resp.StatusCode, Code: v.Code, Msg: errText(v.Error, resp.StatusCode)}
	}
	if !cutjob.IsStream(resp.Header.Get("Content-Type")) {
		if out == nil {
			return nil
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(out) != nil {
			return errors.New("云端返回格式不对")
		}
		return nil
	}
	scan := bufio.NewScanner(resp.Body)
	scan.Buffer(nil, 64<<20)
	for scan.Scan() {
		var v cutjob.AgentRecord
		if json.Unmarshal(scan.Bytes(), &v) != nil {
			return errors.New("云端返回格式不对")
		}
		switch {
		case v.Final != nil:
			b, _ := json.Marshal(v.Final)
			return json.Unmarshal(b, out)
		case v.Error != "":
			return &gatewayError{Status: 502, Code: v.Code, Msg: v.Error}
		case v.Delta != nil && push != nil:
			push(*v.Delta)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errCloudBroken
}

// agentOutcome 查一个任务最后的状态，用来核对拿不准的回执。
func (h *AIHub) agentOutcome(ctx context.Context, project, task string) (string, error) {
	state, after := "", int64(0)
	for {
		var feed struct {
			Events []struct {
				Task  string `json:"taskId"`
				State string `json:"state"`
			} `json:"events"`
			Cursor int64 `json:"cursor"`
			More   bool  `json:"more"`
		}
		q := url.Values{"projectId": {project}, "after": {fmt.Sprint(after)}}
		if err := h.cloudJSON(ctx, http.MethodGet, gwPrefix+"/task-progress?"+q.Encode(), nil, &feed, nil); err != nil {
			return "", err
		}
		for _, e := range feed.Events {
			if e.Task == task {
				state = e.State
			}
		}
		if !feed.More || feed.Cursor <= after {
			return state, nil
		}
		after = feed.Cursor
	}
}
