package cache

import (
	"bufio"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"wimotek/hub-go/internal/config"
)

type SQLStore interface {
	KVGet(key string, now float64) (string, bool)
	KVSet(key, val string, expireAt float64) error
	KVDelete(keys ...string) error
	KVDeletePrefix(prefix string) (int64, error)
	KVPop(key string, now float64) (string, bool)
	KVIncrWithTTL(key string, ttl int, now float64) (int64, error)
	KVCleanupExpired(now float64) (int64, error)
	KVCountActive(now float64) int64
}

type memEntry struct {
	val string
	exp time.Time
}

type Engine struct {
	mu          sync.Mutex
	store       SQLStore
	redisURL    string
	keyPrefix   string
	timeout     time.Duration
	cooldownDur time.Duration

	cooldownUntil time.Time
	lastError     string
	fallbackCount int64
	redisHits     int64
	sqlHits       int64
	memHits       int64

	memMu  sync.RWMutex
	memMap map[string]memEntry

	redisMu      sync.Mutex
	redisConn    net.Conn
	redisReader  *bufio.Reader
	redisConnURL string
}

var (
	global *Engine
	once   sync.Once
)

func Init(store SQLStore) *Engine {
	once.Do(func() {
		global = &Engine{store: store}
		global.syncConfigLocked()
	})
	return global
}

func Get() *Engine {
	if global == nil {
		once.Do(func() {
			global = &Engine{}
		})
	}
	return global
}

func (e *Engine) SetStore(store SQLStore) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.store = store
}

func (e *Engine) ResetClient() {
	e.closeRedisPool()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cooldownUntil = time.Time{}
	e.lastError = ""
	e.syncConfigLocked()
}

func (e *Engine) syncConfigLocked() {
	cfg := config.Get()
	e.redisURL = cfg.EffectiveRedisURL()
	e.keyPrefix = cfg.RedisKeyPrefix
	if e.keyPrefix == "" {
		e.keyPrefix = "xray_hub:"
	}
	t := cfg.RedisTimeoutSec
	if t <= 0 {
		t = 1.5
	}
	e.timeout = time.Duration(t * float64(time.Second))
	cd := cfg.RedisCooldownSeconds
	if cd <= 0 {
		cd = 30
	}
	e.cooldownDur = time.Duration(cd) * time.Second
}

func (e *Engine) redisActive() (string, string, time.Duration, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.syncConfigLocked()
	if e.redisURL == "" {
		return "", e.keyPrefix, e.timeout, false
	}
	if time.Now().Before(e.cooldownUntil) {
		return "", e.keyPrefix, e.timeout, false
	}
	return e.redisURL, e.keyPrefix, e.timeout, true
}

func (e *Engine) tripCooldown(err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.lastError = err.Error()
	e.cooldownUntil = time.Now().Add(e.cooldownDur)
	e.fallbackCount++
}

func (e *Engine) memGet(key string) (string, bool) {
	now := time.Now()
	e.memMu.RLock()
	ent, ok := e.memMap[key]
	e.memMu.RUnlock()
	if !ok {
		return "", false
	}
	if now.After(ent.exp) {
		e.memMu.Lock()
		delete(e.memMap, key)
		e.memMu.Unlock()
		return "", false
	}
	return ent.val, true
}

func (e *Engine) memSet(key, val string, ttl int) {
	if ttl <= 0 {
		ttl = 60
	}
	now := time.Now()
	e.memMu.Lock()
	if e.memMap == nil {
		e.memMap = make(map[string]memEntry, 256)
	}
	if len(e.memMap) > 4096 {
		for k, v := range e.memMap {
			if now.After(v.exp) {
				delete(e.memMap, k)
			}
		}
	}
	e.memMap[key] = memEntry{val: val, exp: now.Add(time.Duration(ttl) * time.Second)}
	e.memMu.Unlock()
}

func (e *Engine) memDel(keys ...string) {
	e.memMu.Lock()
	if e.memMap != nil {
		for _, k := range keys {
			delete(e.memMap, k)
		}
	}
	e.memMu.Unlock()
}

func (e *Engine) memDelPrefix(prefix string) int64 {
	var n int64
	e.memMu.Lock()
	if e.memMap != nil {
		for k := range e.memMap {
			if strings.HasPrefix(k, prefix) {
				delete(e.memMap, k)
				n++
			}
		}
	}
	e.memMu.Unlock()
	return n
}

func (e *Engine) memIncr(key string, ttl int) int64 {
	if ttl <= 0 {
		ttl = 60
	}
	now := time.Now()
	e.memMu.Lock()
	defer e.memMu.Unlock()
	if e.memMap == nil {
		e.memMap = make(map[string]memEntry, 256)
	}
	if len(e.memMap) > 4096 {
		for k, v := range e.memMap {
			if now.After(v.exp) {
				delete(e.memMap, k)
			}
		}
	}
	if ent, ok := e.memMap[key]; ok && now.Before(ent.exp) {
		n, _ := strconv.ParseInt(ent.val, 10, 64)
		n++
		e.memMap[key] = memEntry{val: strconv.FormatInt(n, 10), exp: ent.exp}
		return n
	}
	e.memMap[key] = memEntry{val: "1", exp: now.Add(time.Duration(ttl) * time.Second)}
	return 1
}

func (e *Engine) closeRedisPool() {
	e.redisMu.Lock()
	if e.redisConn != nil {
		_ = e.redisConn.Close()
		e.redisConn = nil
		e.redisReader = nil
		e.redisConnURL = ""
	}
	e.redisMu.Unlock()
}

func (e *Engine) pooledRedisDo(rawURL string, timeout time.Duration, args ...string) (string, bool, error) {
	e.redisMu.Lock()
	defer e.redisMu.Unlock()
	for attempt := 0; attempt < 2; attempt++ {
		if e.redisConn == nil || e.redisConnURL != rawURL {
			if e.redisConn != nil {
				_ = e.redisConn.Close()
				e.redisConn = nil
				e.redisReader = nil
				e.redisConnURL = ""
			}
			conn, r, err := dialRedis(rawURL, timeout)
			if err != nil {
				return "", false, err
			}
			e.redisConn = conn
			e.redisReader = r
			e.redisConnURL = rawURL
		}
		_ = e.redisConn.SetDeadline(time.Now().Add(timeout))
		if err := writeRESP(e.redisConn, args...); err != nil {
			_ = e.redisConn.Close()
			e.redisConn = nil
			e.redisReader = nil
			e.redisConnURL = ""
			if attempt == 0 {
				continue
			}
			return "", false, err
		}
		val, found, err := readRESP(e.redisReader)
		if err != nil {
			_ = e.redisConn.Close()
			e.redisConn = nil
			e.redisReader = nil
			e.redisConnURL = ""
			if attempt == 0 {
				continue
			}
			return "", false, err
		}
		return val, found, nil
	}
	return "", false, errors.New("redis pooled request failed")
}

func (e *Engine) Get(key string) (string, bool) {
	if rurl, prefix, timeout, ok := e.redisActive(); ok {
		res, found, err := e.pooledRedisDo(rurl, timeout, "GET", prefix+key)
		if err == nil {
			if found {
				e.mu.Lock()
				e.redisHits++
				e.mu.Unlock()
				return res, true
			}
			return "", false
		}
		e.tripCooldown(err)
	}
	if val, ok := e.memGet(key); ok {
		e.mu.Lock()
		e.memHits++
		e.mu.Unlock()
		return val, true
	}
	if strings.HasPrefix(key, "rl:") {
		return "", false
	}
	if e.store == nil {
		return "", false
	}
	val, ok := e.store.KVGet(key, float64(time.Now().UnixNano())/1e9)
	if ok {
		e.memSet(key, val, 30)
		e.mu.Lock()
		e.sqlHits++
		e.mu.Unlock()
	}
	return val, ok
}

func (e *Engine) Set(key, val string, ttl int) error {
	if ttl <= 0 {
		ttl = 60
	}
	memTTL := ttl
	if memTTL > 60 {
		memTTL = 60
	}
	e.memSet(key, val, memTTL)
	if rurl, prefix, timeout, ok := e.redisActive(); ok {
		_, _, err := e.pooledRedisDo(rurl, timeout, "SET", prefix+key, val, "EX", strconv.Itoa(ttl))
		if err == nil {
			return nil
		}
		e.tripCooldown(err)
	}
	if strings.HasPrefix(key, "rl:") || e.store == nil {
		return nil
	}
	return e.store.KVSet(key, val, float64(time.Now().UnixNano())/1e9+float64(ttl))
}

func (e *Engine) GetJSON(key string, dst any) bool {
	raw, ok := e.Get(key)
	if !ok || raw == "" {
		return false
	}
	return json.Unmarshal([]byte(raw), dst) == nil
}

func (e *Engine) SetJSON(key string, val any, ttl int) error {
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return e.Set(key, string(b), ttl)
}

func (e *Engine) PopJSON(key string, dst any) bool {
	e.memDel(key)
	if rurl, prefix, timeout, ok := e.redisActive(); ok {
		raw, found, err := e.pooledRedisDo(rurl, timeout, "GETDEL", prefix+key)
		if err == nil {
			if !found || raw == "" {
				return false
			}
			return json.Unmarshal([]byte(raw), dst) == nil
		}
		// Fallback GET+DEL for Redis < 6.2
		raw, found, err2 := e.pooledRedisDo(rurl, timeout, "GET", prefix+key)
		if err2 == nil {
			if found {
				_, _, _ = e.pooledRedisDo(rurl, timeout, "DEL", prefix+key)
				return json.Unmarshal([]byte(raw), dst) == nil
			}
			return false
		}
		e.tripCooldown(err2)
	}
	if e.store == nil {
		return false
	}
	raw, ok := e.store.KVPop(key, float64(time.Now().UnixNano())/1e9)
	if !ok || raw == "" {
		return false
	}
	return json.Unmarshal([]byte(raw), dst) == nil
}

func (e *Engine) Delete(keys ...string) {
	if len(keys) == 0 {
		return
	}
	e.memDel(keys...)
	if rurl, prefix, timeout, ok := e.redisActive(); ok {
		args := make([]string, 0, len(keys)+1)
		args = append(args, "DEL")
		for _, k := range keys {
			args = append(args, prefix+k)
		}
		if _, _, err := e.pooledRedisDo(rurl, timeout, args...); err != nil {
			e.tripCooldown(err)
		}
	}
	if e.store != nil {
		_ = e.store.KVDelete(keys...)
	}
}

func (e *Engine) DeletePrefix(prefix string) int64 {
	deleted := e.memDelPrefix(prefix)
	if rurl, keyPrefix, timeout, ok := e.redisActive(); ok {
		n, err := redisDeleteByPattern(rurl, timeout, keyPrefix+prefix+"*")
		if err == nil {
			deleted += n
		} else {
			e.tripCooldown(err)
		}
	}
	if e.store != nil {
		if n, err := e.store.KVDeletePrefix(prefix); err == nil {
			deleted += n
		}
	}
	return deleted
}

func (e *Engine) IncrWithTTL(key string, ttl int) int64 {
	if ttl <= 0 {
		ttl = 60
	}
	if rurl, prefix, timeout, ok := e.redisActive(); ok {
		val, found, err := e.pooledRedisDo(rurl, timeout, "INCR", prefix+key)
		if err == nil && found {
			n, _ := strconv.ParseInt(val, 10, 64)
			if n == 1 {
				_, _, _ = e.pooledRedisDo(rurl, timeout, "EXPIRE", prefix+key, strconv.Itoa(ttl))
			}
			return n
		}
		if err != nil {
			e.tripCooldown(err)
		}
	}
	if strings.HasPrefix(key, "rl:") || e.store == nil {
		return e.memIncr(key, ttl)
	}
	n, err := e.store.KVIncrWithTTL(key, ttl, float64(time.Now().UnixNano())/1e9)
	if err != nil {
		return e.memIncr(key, ttl)
	}
	return n
}

func (e *Engine) CleanupExpiredSQL() int64 {
	if e.store == nil {
		return 0
	}
	n, err := e.store.KVCleanupExpired(float64(time.Now().UnixNano())/1e9)
	if err != nil {
		return 0
	}
	return n
}

func (e *Engine) Status() map[string]any {
	e.mu.Lock()
	e.syncConfigLocked()
	configured := e.redisURL != ""
	inCooldown := time.Now().Before(e.cooldownUntil)
	lastErr := e.lastError
	e.mu.Unlock()

	backend := "sql_cache"
	if configured && !inCooldown {
		backend = "redis"
	}
	return map[string]any{
		"backend":          backend,
		"redis_configured": configured,
		"degraded":         configured && inCooldown,
		"last_error":       lastErr,
	}
}

func parseRedisInfoField(info, key string) string {
	prefix := key + ":"
	for _, line := range strings.Split(info, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	return ""
}

func (e *Engine) DetailedStatus() map[string]any {
	e.mu.Lock()
	e.syncConfigLocked()
	rurl := e.redisURL
	prefix := e.keyPrefix
	inCooldown := time.Now().Before(e.cooldownUntil)
	cdRemain := 0
	if inCooldown {
		cdRemain = int(time.Until(e.cooldownUntil).Seconds())
		if cdRemain < 1 {
			cdRemain = 1
		}
	}
	lastErr := e.lastError
	fbCount := e.fallbackCount
	rHits := e.redisHits
	sHits := e.sqlHits
	timeout := e.timeout
	store := e.store
	e.mu.Unlock()

	backend := "sql_cache"
	redisOK := false
	latencyMs := 0.0
	var pingMs any = nil
	redisVersion := ""
	usedMemHuman := ""
	var connectedClients any = nil
	var dbSize any = nil

	if rurl != "" && !inCooldown {
		t0 := time.Now()
		if _, _, err := e.pooledRedisDo(rurl, timeout, "PING"); err == nil {
			redisOK = true
			backend = "redis"
			latencyMs = math.Round((float64(time.Since(t0).Microseconds())/1000.0)*100) / 100
			pingMs = latencyMs

			if infoSrv, ok, err := e.pooledRedisDo(rurl, timeout, "INFO", "server"); err == nil && ok {
				redisVersion = parseRedisInfoField(infoSrv, "redis_version")
			}
			if infoMem, ok, err := e.pooledRedisDo(rurl, timeout, "INFO", "memory"); err == nil && ok {
				usedMemHuman = parseRedisInfoField(infoMem, "used_memory_human")
			}
			if infoCli, ok, err := e.pooledRedisDo(rurl, timeout, "INFO", "clients"); err == nil && ok {
				if v := parseRedisInfoField(infoCli, "connected_clients"); v != "" {
					if n, err2 := strconv.Atoi(v); err2 == nil {
						connectedClients = n
					}
				}
			}
			if ds, ok, err := e.pooledRedisDo(rurl, timeout, "DBSIZE"); err == nil && ok {
				if n, err2 := strconv.ParseInt(strings.TrimSpace(ds), 10, 64); err2 == nil {
					dbSize = n
				}
			}
		} else {
			lastErr = err.Error()
		}
	}

	var sqlEntries int64
	if store != nil {
		sqlEntries = store.KVCountActive(float64(time.Now().UnixNano()) / 1e9)
	}

	return map[string]any{
		"backend":            backend,
		"configured":         rurl != "",
		"redis_configured":   rurl != "",
		"redis_url_masked":   config.MaskRedisURL(rurl),
		"redis_healthy":      redisOK,
		"redis_connected":    redisOK,
		"ping_ms":            pingMs,
		"redis_latency_ms":   latencyMs,
		"redis_version":      redisVersion,
		"used_memory_human":  usedMemHuman,
		"connected_clients":  connectedClients,
		"dbsize":             dbSize,
		"sql_cache_entries":  sqlEntries,
		"degraded":           rurl != "" && !redisOK,
		"cooldown_remaining": cdRemain,
		"key_prefix":         prefix,
		"last_error":         lastErr,
		"fallback_count":     fbCount,
		"redis_hits":         rHits,
		"sql_hits":           sHits,
	}
}

func TestRedisConnection(rawURL string) (bool, string) {
	u := config.NormalizeRedisURL(rawURL)
	if u == "" {
		return false, "Redis 连接地址为空"
	}
	timeout := time.Duration(config.Get().RedisTimeoutSec * float64(time.Second))
	if timeout < 500*time.Millisecond {
		timeout = 1500 * time.Millisecond
	}
	t0 := time.Now()
	val, _, err := redisDo(u, timeout, "PING")
	if err != nil {
		return false, fmt.Sprintf("Redis 连接失败: %v", err)
	}
	ms := float64(time.Since(t0).Microseconds()) / 1000.0
	return true, fmt.Sprintf("Redis 连通正常 (%s, %.1fms)", val, ms)
}

// --- Zero-dependency minimal RESP2 client ---

func dialRedis(rawURL string, timeout time.Duration) (net.Conn, *bufio.Reader, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, nil, err
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		port = "6379"
	}
	addr := net.JoinHostPort(host, port)
	dialer := &net.Dialer{Timeout: timeout}
	var conn net.Conn
	if strings.EqualFold(u.Scheme, "rediss") {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{MinVersion: tls.VersionTLS12})
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return nil, nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	r := bufio.NewReader(conn)

	if u.User != nil {
		pwd, hasPwd := u.User.Password()
		user := u.User.Username()
		if hasPwd && pwd != "" {
			if user != "" && user != "default" {
				if err := writeRESP(conn, "AUTH", user, pwd); err != nil {
					_ = conn.Close()
					return nil, nil, err
				}
			} else {
				if err := writeRESP(conn, "AUTH", pwd); err != nil {
					_ = conn.Close()
					return nil, nil, err
				}
			}
			if _, _, err := readRESP(r); err != nil {
				_ = conn.Close()
				return nil, nil, err
			}
		}
	}
	dbPath := strings.TrimPrefix(u.Path, "/")
	if dbPath != "" && dbPath != "0" {
		if _, err := strconv.Atoi(dbPath); err == nil {
			if err := writeRESP(conn, "SELECT", dbPath); err != nil {
				_ = conn.Close()
				return nil, nil, err
			}
			if _, _, err := readRESP(r); err != nil {
				_ = conn.Close()
				return nil, nil, err
			}
		}
	}
	return conn, r, nil
}

func redisDo(rawURL string, timeout time.Duration, args ...string) (string, bool, error) {
	conn, r, err := dialRedis(rawURL, timeout)
	if err != nil {
		return "", false, err
	}
	defer conn.Close()
	if err := writeRESP(conn, args...); err != nil {
		return "", false, err
	}
	return readRESP(r)
}

func redisDeleteByPattern(rawURL string, timeout time.Duration, pattern string) (int64, error) {
	conn, r, err := dialRedis(rawURL, timeout)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	var deleted int64
	cursor := "0"
	for i := 0; i < 64; i++ {
		if err := writeRESP(conn, "SCAN", cursor, "MATCH", pattern, "COUNT", "200"); err != nil {
			return deleted, err
		}
		nextCursor, keys, err := readScanResp(r)
		if err != nil {
			return deleted, err
		}
		if len(keys) > 0 {
			args := append([]string{"DEL"}, keys...)
			if err := writeRESP(conn, args...); err == nil {
				if val, _, err2 := readRESP(r); err2 == nil {
					n, _ := strconv.ParseInt(val, 10, 64)
					deleted += n
				}
			}
		}
		cursor = nextCursor
		if cursor == "0" || cursor == "" {
			break
		}
	}
	return deleted, nil
}

func writeRESP(w io.Writer, args ...string) error {
	var sb strings.Builder
	fmt.Fprintf(&sb, "*%d\r\n", len(args))
	for _, a := range args {
		fmt.Fprintf(&sb, "$%d\r\n%s\r\n", len(a), a)
	}
	_, err := io.WriteString(w, sb.String())
	return err
}

func readRESP(r *bufio.Reader) (string, bool, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return "", false, err
	}
	line = strings.TrimRight(line, "\r\n")
	if len(line) == 0 {
		return "", false, errors.New("empty RESP reply")
	}
	switch line[0] {
	case '+':
		return line[1:], true, nil
	case ':':
		return line[1:], true, nil
	case '-':
		return "", false, errors.New(line[1:])
	case '$':
		n, err := strconv.Atoi(line[1:])
		if err != nil {
			return "", false, err
		}
		if n < 0 {
			return "", false, nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", false, err
		}
		return string(buf[:n]), true, nil
	default:
		return line, true, nil
	}
}

func readScanResp(r *bufio.Reader) (string, []string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return "0", nil, err
	}
	line = strings.TrimRight(line, "\r\n")
	if !strings.HasPrefix(line, "*2") {
		return "0", nil, fmt.Errorf("unexpected SCAN reply: %s", line)
	}
	cursor, _, err := readRESP(r)
	if err != nil {
		return "0", nil, err
	}
	arrLine, err := r.ReadString('\n')
	if err != nil {
		return cursor, nil, err
	}
	arrLine = strings.TrimRight(arrLine, "\r\n")
	if !strings.HasPrefix(arrLine, "*") {
		return cursor, nil, errors.New("invalid SCAN keys array")
	}
	cnt, err := strconv.Atoi(arrLine[1:])
	if err != nil || cnt <= 0 {
		return cursor, nil, nil
	}
	keys := make([]string, 0, cnt)
	for i := 0; i < cnt; i++ {
		k, ok, err := readRESP(r)
		if err != nil {
			return cursor, keys, err
		}
		if ok {
			keys = append(keys, k)
		}
	}
	return cursor, keys, nil
}
