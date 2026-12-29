package soundgw

import "time"

// Tune 只在测试里能用：换时钟、加断点、缩短重试间隔。
func (o Options) Tune(now func() time.Time, hook func(string), retry time.Duration) Options {
	o.now, o.hook, o.retry = now, hook, retry
	return o
}

func Expire(j Jobs) { j.(*jobs).expire() }
