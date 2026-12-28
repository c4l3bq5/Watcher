package doorbell

import (
	"log/slog"
	"sync"
	"time"
)

type WakeEvent struct {
	Reason string
	SentAt time.Time
}

type DeviceStatus struct {
	OnlineNow            bool
	StreamConnectedAt    *time.Time
	LastDisconnectAt     *time.Time
	LastDisconnectReason *string
}

type Metrics struct {
	ActiveStreams       int               `json:"activeStreams"`
	TotalWakes          uint64            `json:"totalWakes"`
	CoalescedWakes      uint64            `json:"coalescedWakes"`
	WakesNoClient       uint64            `json:"wakesNoClient"`
	WakeTimeouts        uint64            `json:"wakeTimeouts"`
	CheckinLatencyCount uint64            `json:"checkinLatencyCount"`
	CheckinLatencyAvgMs float64           `json:"checkinLatencyAvgMs"`
	CheckinLatencyMaxMs int64             `json:"checkinLatencyMaxMs"`
	LatencyBuckets      map[string]uint64 `json:"latencyBuckets"`
}

type disconnectInfo struct {
	at     time.Time
	reason string
}

type pendingWake struct {
	gen    uint64
	sentAt time.Time
	reason string
	timer  *time.Timer
}

type session struct {
	deviceID    string
	groupID     string
	connectedAt time.Time
	ch          chan WakeEvent
	done        chan struct{}
	closeOnce   sync.Once
	reason      string
}

type Subscription struct {
	DeviceID string
	Ch       <-chan WakeEvent
	Done     <-chan struct{}
	hub      *Hub
	sess     *session
}

func (s *Subscription) SetDisconnectReason(reason string) {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	if s.sess.reason == "" {
		s.sess.reason = reason
	}
}

func (s *Subscription) Unsubscribe() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.hub.removeLocked(s.sess, "stream_closed")
}

type Hub struct {
	logger      *slog.Logger
	wakeTimeout time.Duration

	mu             sync.Mutex
	closed         bool
	nextGen        uint64
	clients        map[string]*session
	pendingWakes   map[string]*pendingWake
	lastDisconnect map[string]disconnectInfo

	totalWakes     uint64
	coalescedWakes uint64
	wakesNoClient  uint64
	wakeTimeouts   uint64
	latencyCount   uint64
	latencySumMs   int64
	latencyMaxMs   int64
	buckets        [5]uint64
}

func NewHub(logger *slog.Logger, wakeTimeout time.Duration) *Hub {
	if wakeTimeout <= 0 {
		wakeTimeout = 15 * time.Second
	}
	return &Hub{
		logger:         logger,
		wakeTimeout:    wakeTimeout,
		clients:        make(map[string]*session),
		pendingWakes:   make(map[string]*pendingWake),
		lastDisconnect: make(map[string]disconnectInfo),
	}
}

func (h *Hub) Subscribe(deviceID, groupID string) (*Subscription, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, false
	}
	if old, ok := h.clients[deviceID]; ok {
		h.removeLocked(old, "replaced")
	}
	sess := &session{
		deviceID:    deviceID,
		groupID:     groupID,
		connectedAt: time.Now().UTC(),
		ch:          make(chan WakeEvent, 1),
		done:        make(chan struct{}),
	}
	h.clients[deviceID] = sess
	if h.logger != nil {
		h.logger.Info("doorbell_connected",
			"device_id", deviceID,
			"group_id", groupID,
			"active_streams", len(h.clients),
		)
	}
	return &Subscription{
		DeviceID: deviceID,
		Ch:       sess.ch,
		Done:     sess.done,
		hub:      h,
		sess:     sess,
	}, true
}

func (h *Hub) WakeDevice(deviceID, reason string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	sess, ok := h.clients[deviceID]
	if !ok {
		h.wakesNoClient++
		if h.logger != nil {
			h.logger.Debug("doorbell_wake_no_client",
				"device_id", deviceID,
				"reason", reason,
			)
		}
		return false
	}
	return h.wakeLocked(deviceID, sess, reason, time.Now().UTC())
}

func (h *Hub) WakeGroup(groupID, reason string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now().UTC()
	count := 0
	for id, sess := range h.clients {
		if sess.groupID == groupID {
			if h.wakeLocked(id, sess, reason, now) {
				count++
			}
		}
	}
	return count
}

func (h *Hub) UpdateGroupAndWake(deviceID, newGroupID, reason string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	sess, ok := h.clients[deviceID]
	if !ok {
		h.wakesNoClient++
		return false
	}
	sess.groupID = newGroupID
	return h.wakeLocked(deviceID, sess, reason, time.Now().UTC())
}

func (h *Hub) Disconnect(deviceID, reason string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.clearPendingWakeLocked(deviceID)
	if sess, ok := h.clients[deviceID]; ok {
		h.removeLocked(sess, reason)
	}
}

func (h *Hub) CloseAll(reason string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for id, pw := range h.pendingWakes {
		pw.timer.Stop()
		delete(h.pendingWakes, id)
	}
	for _, sess := range h.clients {
		h.removeLocked(sess, reason)
	}
}

func (h *Hub) RecordCheckin(deviceID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	pw, ok := h.pendingWakes[deviceID]
	if !ok {
		return
	}
	pw.timer.Stop()
	delete(h.pendingWakes, deviceID)

	latencyMs := time.Since(pw.sentAt).Milliseconds()
	if latencyMs < 0 {
		latencyMs = 0
	}
	h.latencyCount++
	h.latencySumMs += latencyMs
	if latencyMs > h.latencyMaxMs {
		h.latencyMaxMs = latencyMs
	}
	switch {
	case latencyMs <= 500:
		h.buckets[0]++
	case latencyMs <= 2000:
		h.buckets[1]++
	case latencyMs <= 5000:
		h.buckets[2]++
	case latencyMs <= 15000:
		h.buckets[3]++
	default:
		h.buckets[4]++
	}
	if h.logger != nil {
		h.logger.Info("doorbell_checkin",
			"device_id", deviceID,
			"reason", pw.reason,
			"latency_ms", latencyMs,
		)
	}
}

func (h *Hub) SnapshotDevice(deviceID string) DeviceStatus {
	h.mu.Lock()
	defer h.mu.Unlock()
	var st DeviceStatus
	if sess, ok := h.clients[deviceID]; ok {
		t := sess.connectedAt
		st.OnlineNow = true
		st.StreamConnectedAt = &t
	}
	if ld, ok := h.lastDisconnect[deviceID]; ok {
		t := ld.at
		reason := ld.reason
		st.LastDisconnectAt = &t
		st.LastDisconnectReason = &reason
	}
	return st
}

func (h *Hub) Metrics() Metrics {
	h.mu.Lock()
	defer h.mu.Unlock()
	var avg float64
	if h.latencyCount > 0 {
		avg = float64(h.latencySumMs) / float64(h.latencyCount)
	}
	return Metrics{
		ActiveStreams:       len(h.clients),
		TotalWakes:          h.totalWakes,
		CoalescedWakes:      h.coalescedWakes,
		WakesNoClient:       h.wakesNoClient,
		WakeTimeouts:        h.wakeTimeouts,
		CheckinLatencyCount: h.latencyCount,
		CheckinLatencyAvgMs: avg,
		CheckinLatencyMaxMs: h.latencyMaxMs,
		LatencyBuckets: map[string]uint64{
			"le_500ms":   h.buckets[0],
			"le_2000ms":  h.buckets[1],
			"le_5000ms":  h.buckets[2],
			"le_15000ms": h.buckets[3],
			"gt_15000ms": h.buckets[4],
		},
	}
}

func (h *Hub) wakeLocked(deviceID string, sess *session, reason string, now time.Time) bool {
	h.totalWakes++
	ev := WakeEvent{Reason: reason, SentAt: now}
	select {
	case sess.ch <- ev:
		if _, exists := h.pendingWakes[deviceID]; !exists {
			h.nextGen++
			gen := h.nextGen
			timer := time.AfterFunc(h.wakeTimeout, func() {
				h.onWakeTimeout(deviceID, gen)
			})
			h.pendingWakes[deviceID] = &pendingWake{
				gen:    gen,
				sentAt: now,
				reason: reason,
				timer:  timer,
			}
		}
		if h.logger != nil {
			h.logger.Debug("doorbell_wake_sent",
				"device_id", deviceID,
				"reason", reason,
			)
		}
		return true
	default:
		h.coalescedWakes++
		if h.logger != nil {
			h.logger.Debug("doorbell_wake_coalesced",
				"device_id", deviceID,
				"reason", reason,
			)
		}
		return true
	}
}

func (h *Hub) onWakeTimeout(deviceID string, gen uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	pw, ok := h.pendingWakes[deviceID]
	if !ok || pw.gen != gen {
		return
	}
	delete(h.pendingWakes, deviceID)
	h.wakeTimeouts++
	_, online := h.clients[deviceID]
	if h.logger != nil {
		h.logger.Warn("doorbell_wake_timeout",
			"device_id", deviceID,
			"reason", pw.reason,
			"waited_ms", time.Since(pw.sentAt).Milliseconds(),
			"online_now", online,
		)
	}
}

func (h *Hub) clearPendingWakeLocked(deviceID string) {
	if pw, ok := h.pendingWakes[deviceID]; ok {
		pw.timer.Stop()
		delete(h.pendingWakes, deviceID)
	}
}

func (h *Hub) removeLocked(sess *session, fallbackReason string) {
	if sess.reason == "" {
		sess.reason = fallbackReason
	}
	reason := sess.reason
	if cur, ok := h.clients[sess.deviceID]; ok && cur == sess {
		delete(h.clients, sess.deviceID)
	}
	wasClosed := false
	sess.closeOnce.Do(func() {
		close(sess.done)
		wasClosed = true
	})
	if wasClosed {
		h.lastDisconnect[sess.deviceID] = disconnectInfo{at: time.Now().UTC(), reason: reason}
		if h.logger != nil {
			h.logger.Info("doorbell_disconnected",
				"device_id", sess.deviceID,
				"group_id", sess.groupID,
				"reason", reason,
				"active_streams", len(h.clients),
			)
		}
	}
}