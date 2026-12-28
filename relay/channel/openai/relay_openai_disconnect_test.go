package openai

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newMockSSEUsageServer(t *testing.T, totalChunks int, finalCompletionTokens int) (*httptest.Server, *atomic.Int32, chan struct{}) {
	t.Helper()
	var sent atomic.Int32
	canceled := make(chan struct{})
	testDone := make(chan struct{})
	var closeOnce atomic.Bool
	markCanceled := func() {
		if closeOnce.CompareAndSwap(false, true) {
			close(canceled)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		for i := 1; i <= totalChunks; i++ {
			select {
			case <-r.Context().Done():
				markCanceled()
				return
			case <-testDone:
				return
			default:
			}
			var frame string
			if i == totalChunks {
				frame = fmt.Sprintf(
					"data: {\"id\":\"chatcmpl-test\",\"object\":\"chat.completion.chunk\",\"created\":1700000000,\"model\":\"gpt-4o\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hello world \"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":%d,\"total_tokens\":%d}}\n\ndata: [DONE]\n\n",
					finalCompletionTokens,
					10+finalCompletionTokens,
				)
			} else {
				frame = fmt.Sprintf(
					"data: {\"id\":\"chatcmpl-test\",\"object\":\"chat.completion.chunk\",\"created\":1700000000,\"model\":\"gpt-4o\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hello world \"},\"finish_reason\":null}]}\n\n",
				)
			}
			if _, err := w.Write([]byte(frame)); err != nil {
				markCanceled()
				return
			}
			sent.Add(1)
			flusher.Flush()
			select {
			case <-r.Context().Done():
				markCanceled()
				return
			case <-testDone:
				return
			case <-time.After(15 * time.Millisecond):
			}
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(testDone) })
	return server, &sent, canceled
}

func TestOaiStreamHandler_C0CompleteAndC1DisconnectPartialUsage(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })

	const totalChunks = 40
	const finalCompletionTokens = 120

	t.Run("C0 complete stream uses exact upstream usage", func(t *testing.T) {
		server, sent, _ := newMockSSEUsageServer(t, totalChunks, finalCompletionTokens)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		info := &relaycommon.RelayInfo{
			RelayMode:   relayconstant.RelayModeChatCompletions,
			IsStream:    true,
			DisablePing: true,
			ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gpt-4o"},
		}
		info.SetEstimatePromptTokens(10)

		req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, server.URL, nil)
		require.NoError(t, err)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)

		usage, apiErr := OaiStreamHandler(c, info, resp)
		require.Nil(t, apiErr)
		require.NotNil(t, usage)
		assert.Equal(t, int32(totalChunks), sent.Load())
		assert.Equal(t, finalCompletionTokens, usage.CompletionTokens)
		assert.Equal(t, relaycommon.StreamEndReasonDone, info.StreamStatus.EndReason)
	})

	t.Run("C1 disconnect after 2 chunks cancels upstream and estimates partial usage", func(t *testing.T) {
		server, sent, canceled := newMockSSEUsageServer(t, totalChunks, finalCompletionTokens)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		reqCtx, cancel := context.WithCancel(context.Background())
		defer cancel()
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil).WithContext(reqCtx)
		info := &relaycommon.RelayInfo{
			RelayMode:   relayconstant.RelayModeChatCompletions,
			IsStream:    true,
			DisablePing: true,
			ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gpt-4o"},
		}
		info.SetEstimatePromptTokens(10)

		req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, server.URL, nil)
		require.NoError(t, err)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)

		go func() {
			for {
				if sent.Load() >= 2 {
					cancel()
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
		}()

		usage, apiErr := OaiStreamHandler(c, info, resp)
		require.Nil(t, apiErr)
		require.NotNil(t, usage)

		select {
		case <-canceled:
		case <-time.After(2 * time.Second):
			t.Fatal("upstream stream did not observe cancellation after client disconnect")
		}

		assert.Equal(t, relaycommon.StreamEndReasonClientGone, info.StreamStatus.EndReason)
		assert.Less(t, int(sent.Load()), 20, "upstream kept sending chunks after client canceled")
		assert.Greater(t, usage.CompletionTokens, 0, "expected partial output tokens to be billed")
		assert.Less(t, usage.CompletionTokens, finalCompletionTokens, "disconnected stream must not be billed full un-generated usage")
	})
}
