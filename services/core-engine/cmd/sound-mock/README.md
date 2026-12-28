# 声音设计联调服务

接口、报价、会员积分、任务库都是正式的代码，只有供应商、存储桶和登录是模拟的。只监听 127.0.0.1，不连外网，不打进安装包。

```sh
cd services/core-engine
go run ./cmd/sound-mock                      # http://127.0.0.1:8799
go run ./cmd/sound-mock -data /tmp/sd-mock   # 指定目录：重启后任务和余额还在
```

登录：任何非空的 `Authorization: Bearer <账号>`，值就是账号名，例如 `demo`；`expired` 表示登录过期（401）；不带就是没登录（401）。后台接口不检查身份。

| 参数 | 默认 | 说明 |
|---|---|---|
| `-port` | 8799 | 0 表示随机端口 |
| `-generate` `-split` | 8s 5s | 各步耗时 |
| `-generate-result` | ok | `reject` 拒绝全退；`uncertain` 不确定，全退并待核对 |
| `-split-result` | ok | `reject-once` 重试后成功；`reject`、`uncertain` 只交付完整音轨、只扣基础价 |
| `-silent` | 空 | 拆出来全静音的类，例如 `voice`：不交付、不收费，放进 `empty` |
| `-balance` | 1280 | 每个账号的初始积分 |
| `-member` | 关 | 新账号是会员，九折 |
| `-closed` | 空 | 没开放的类，例如 `music,voice` |

不用重启，随时能改（没写的保持原样），下一次调用生效：

```sh
curl localhost:8799/mock      # 当前设置、调用次数、demo 的账本；别的账号加 ?user=
curl localhost:8799/mock -d '{"split":"reject","generateMs":3000}'
curl localhost:8799/mock -d '{"silent":["voice"]}'          # 恢复用 []
curl localhost:8799/mock -d '{"user":"demo","balanceMicros":0}'
curl localhost:8799/mock -d '{"user":"demo","member":true}'  # 变成会员，九折
curl localhost:8799/mock -d '{"closedKinds":["music"],"mode":"live"}'
```

走一遍：

```sh
A='Authorization: Bearer demo'; U=http://127.0.0.1:8799/api/v1/cut/sound
ffmpeg -v error -y -f lavfi -i testsrc=size=1280x720:rate=30:duration=10 -an -c:v libx264 -pix_fmt yuv420p t.mp4
V=$(curl -s $U/config -H "$A" | jq -r .version)
Q=$(curl -s $U/quotes -H "$A" -d "{\"action\":\"design\",\"kinds\":[\"fx\",\"foley\",\"music\",\"voice\",\"ambience\"],\"durationUs\":10000000,\"configVersion\":\"$V\"}" | jq -r .quoteId)
M="{\"quoteId\":\"$Q\",\"requestId\":\"r1\",\"prompt\":\"雨夜\",\"sha256\":\"$(sha256sum t.mp4 | cut -d' ' -f1)\"}"
curl -s $U/jobs -H "$A" -F "meta=$M" -F media=@t.mp4
curl -s $U/requests/r1 -H "$A"               # 等到 ready
curl -s $U/jobs/<jobId>/tracks/full -H "$A" -o full.wav
```

注意：
- 单价：基础 0.6，特殊音效、拟音、人声各 0.3，音乐 0.4，环境声 0.2，拆分每条 0.2（积分/秒）。可以在后台页面改，用 `-data` 时重启后保留。
- 登录过期和没登录都返回 401，错误码相同，和正式一致。
- 画面和真实上传一样检查：无声、H.264、不分片的 MP4，4–60 秒，和报价相差不超过 0.1 秒，≤22 MiB，12–60 帧；每边 300–6000，总像素 172800–2086876，长宽比不超过 2.5。不符合返回 400，不冻结。
- 拆分上传 PCM16 WAV，全静音的会拒绝。模拟的「拆分」只是按频段切开，几条加起来约等于原声。
- 生成的完整音轨等于各分轨逐采样相加，可以用来核对对齐。
- Go 测试里可以直接用 `soundmock.New(...)`，它就是一个 `http.Handler`。
