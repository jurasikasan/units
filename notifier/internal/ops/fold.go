package ops

import (
	"context"
	"fmt"
	"time"

	sharedOps "github.com/jurasikasan/units/shared/ops"

	"github.com/go-redis/redis/v8"
)

// Folds keeps what repeats of a failure have been folded, in Redis, so that
// every copy of the notifier reading one stream folds into the same count and
// a recovery read by one copy ends a fold opened by another.
//
// One hash per service and stage, its fields per dedupe key: l:<key> the time
// the last message for that key was sent, s:<key> how many were folded since.
// A send renews the hash's lifetime to ten cooldowns; an entry older than
// that counts as never seen. Every change is one Lua script, so two copies
// racing on one key fold correctly.
type Folds struct {
	rdb      *redis.Client
	cooldown time.Duration
	prefix   string

	now func() time.Time
}

// NewFolds keeps its folds under prefix (for example "notifier:fold:").
func NewFolds(rdb *redis.Client, cooldown time.Duration, prefix string) *Folds {
	return &Folds{rdb: rdb, cooldown: cooldown, prefix: prefix, now: time.Now}
}

func (f *Folds) horizon() time.Duration { return f.cooldown * 10 }

func (f *Folds) key(service, stage string) string { return f.prefix + service + "|" + stage }

var allowScript = redis.NewScript(`
local h, dk = KEYS[1], ARGV[1]
local now, cd, hz = tonumber(ARGV[2]), tonumber(ARGV[3]), tonumber(ARGV[4])
local last = redis.call('HGET', h, 'l:' .. dk)
local n = 0
if last and now - tonumber(last) <= hz then
  if now - tonumber(last) < cd then
    redis.call('HINCRBY', h, 's:' .. dk, 1)
    return {0, 0}
  end
  n = tonumber(redis.call('HGET', h, 's:' .. dk) or '0')
end
redis.call('HSET', h, 'l:' .. dk, now, 's:' .. dk, 0)
redis.call('PEXPIRE', h, hz)
return {1, n}
`)

// Allow says whether e goes out, and how many repeats of it were folded since
// the last one that did. The first of a key goes out; the rest within the
// cooldown are folded. A zero cooldown folds nothing and keeps nothing. When
// Redis cannot be asked, the event goes out: an alert sent twice is better
// than one lost.
func (f *Folds) Allow(ctx context.Context, e sharedOps.Event) (send bool, suppressed int, err error) {
	if f.cooldown <= 0 {
		return true, 0, nil
	}
	res, err := allowScript.Run(ctx, f.rdb, []string{f.key(e.Service, e.Stage)},
		e.DedupeKey(), f.now().UnixMilli(), f.cooldown.Milliseconds(), f.horizon().Milliseconds()).Int64Slice()
	if err != nil || len(res) != 2 {
		return true, 0, fmt.Errorf("fold %s/%s: %v", e.Service, e.Stage, err)
	}
	return res[0] == 1, int(res[1]), nil
}

var resolveScript = redis.NewScript(`
local h = KEYS[1]
local now, hz = tonumber(ARGV[1]), tonumber(ARGV[2])
local all = redis.call('HGETALL', h)
local fields = {}
for i = 1, #all, 2 do fields[all[i]] = all[i + 1] end
local sum = 0
for f, v in pairs(fields) do
  if string.sub(f, 1, 2) == 'l:' and now - tonumber(v) <= hz then
    sum = sum + tonumber(fields['s:' .. string.sub(f, 3)] or '0')
  end
end
redis.call('DEL', h)
return sum
`)

// Resolve ends every fold of service/stage, whatever its reason, so the next
// failure there is sent at once. It returns how many repeats were folded and
// not yet told.
func (f *Folds) Resolve(ctx context.Context, service, stage string) (suppressed int, err error) {
	n, err := resolveScript.Run(ctx, f.rdb, []string{f.key(service, stage)},
		f.now().UnixMilli(), f.horizon().Milliseconds()).Int()
	if err != nil {
		return 0, fmt.Errorf("resolve %s/%s: %w", service, stage, err)
	}
	return n, nil
}
