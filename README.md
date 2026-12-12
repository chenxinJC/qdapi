# qdapi - 起点读书福利中心自动领奖

自动完成起点 App 福利中心的每日任务：宝箱、8 个每日任务、看广告得积分、更多任务，并把结果打印出来。

> 2025-12 已修复「脚本跑不起来」的问题，详见 [2025-12 修复记录](#2025-12-修复记录)。

## 快速开始

```bash
# 1. 抓包拿到 4 个值填进 config.json（见下）
# 2. 先体检：不领奖，只验证凭据/签到状态/任务清单
go run ./cmd -check

# 3. 正式执行（默认 1,2,3,4,5 全部任务）
go run ./cmd

# 只跑指定任务，任务间隔 5 秒
go run ./cmd -task 2,3 -interval 5
```

编译成单文件：

```bash
go build -o qdapi.exe ./cmd
./qdapi.exe -check
```

### 命令行参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-config` | `./config.json` | 配置文件路径 |
| `-task` | 取配置里的 `TaskType` | 覆盖任务类型，逗号分隔：`1,2,3,4,5` |
| `-check` | `false` | 只体检：校验凭据、打印余额/本周签到/任务清单，**不签到不领奖** |
| `-interval` | `15` | 每个任务之间的间隔秒数 |
| `-legacy` | `true` | 表单参数拼进 URL query。**默认必须为 true**，见下方说明 |
| `-proxy` | `false` | 强制走本机 `localhost:8888` 抓包代理（macOS 下默认开启） |
| `-v` | `false` | 打印解密后的签名分段，排查签名问题用 |

## 抓包取值

起点 App 随便访问一下福利中心，抓包 `https://h5.if.qidian.com` 任意链接中的以下四个值：

+ header 中的
  + `SDKSign`
+ header → cookie 中的
  + `QDInfo`
  + `ywkey`（每月需要更新一次）
  + `ywguid`

放入 `config.json`。

## `config.json` 解释

+ 示例文件是多账号结构（每个账号并行处理），请自行增减
+ `SDKSign,QDInfo,ywkey,ywguid` 为抓包数据
+ `TaskType` 是要运行的任务：
  + `1`：一小时一个的宝箱（**接口在宝箱未开放时返回 `null`，脚本会自动跳过**）
  + `2`：每天的 8 个任务（可瞬间执行完，暂定 15s 间隔降低风控风险）
  + `3`：看 3 个广告得 10 点的任务
  + `4`：更多任务
    + 目前仅支持 **前往游戏中心玩游戏 10 分钟奖励 10 点币**（每 30s 一次心跳，累计 20 次，需要 10 分钟）
    + 没有破解 imei 相关加密，多账号时只能使用多台手机的 cookie，否则后台不计算时长
  + `5`：阅读页广告任务（`ReadingPageTaskModule`，TaskType=300）
    + 服务端校验真实阅读页广告曝光，脚本提交一律返回 `Result=-10003`，**默认跳过**
+ 各任务并行处理，`2` 需要 `8*15s`、`4` 需要 10min，同时跑 2、4 约 10min
+ 缺字段的账号会被跳过并打印提示，不会让整次运行失败

## 本地运行

+ 直接用 `go run ./cmd`，或编译 `go build -o qdapi.exe ./cmd` 后运行
+ 修改 `config.json` 中数据即可

## GitHub Action 每天自动运行（推荐）

+ fork 本项目并修改 `config.json`
+ 如果怕 `config.json` 信息泄露，请设置为 private，或改用仓库 Secrets/Variables 注入

## 其他平台

+ 修改 `config.json` 后交叉编译对应平台执行文件
+ vercel-function / 云函数 / NAS / 路由器 / 手机
+ 云函数对执行时长有限制的，请删掉任务 `4`

## 2025-12 修复记录

### 1. 直接崩溃：`slice bounds out of range [:1]`

`adv/mainPage` 的 `SurpriseBenefit` 字段在宝箱未开放时返回 `null`（解出来是空串），
旧代码 `task.go` 里用

```go
if surprise.IntervalTime[:1] != "-" {
```

对空字符串取 `[:1]`，直接

```
panic: runtime error: slice bounds out of range [:1] with length 0
```

脚本在第一个任务之前就崩了，表现为「完全用不了」。

修复：`SurpriseBenefit` 改为指针类型，`TaskId` 为空直接跳过；`Meta` 的字段读写全部加越界保护
（`sign/metarw.go` 的 `Sget/Get/Modify` 返回 `ErrOutOfRange` 而不是 panic）；任务里
`wg.Add` 移到 goroutine 外、`errors.Join` 汇总错误，单个任务失败不再影响其它任务。

### 2. 签名把 QDInfo 截断了

旧 `sign/meta.go` 解析 QDInfo 时用了
`[:len(QDInfoStruct)-5]`，把解出来的 20 段硬截成 15 段，
SDKSign 的 App 版本号、`user_id` 等段落错位，服务端校验容易飘。

修复：不再截断，按实际段数解析；`Meta.Sign(uri)` 在同一毫秒内同时生成 QDInfo 与 SDKSign
（两段密文里的时间戳必须一致，否则服务端判签名错误）。

### 3. 表单必须走 URL query

真机抓包 `finishWatch` 是 `POST` + `--data`（body），但按 body 发送时服务端一律返回

```
HTTP 402: {"Result":-3,"Message":"签名错误"}
```

原因是 body 形态下服务端参与签名的参数集包含了一整套风控字段
（`BanId/BanMessage/CaptchaAId/CaptchaType/CaptchaURL/Challenge/Gt/NewCaptcha/Offline/PhoneNumber/SessionKey`），
缺一个就对不上。

实测**把表单参数拼进 URL query**（即 `-legacy=true`，默认）签名可以通过，并且真能领到奖励：

```
✔ 任务[10-3点订阅券](1187541257036955648) 第1次领到: 10点章节卡
✔ 任务[10-3点订阅券](1187541257036955648) 第2次领到: +5积分
```

`-legacy=false` 保留 body 形态供后续逆向风控字段集时使用，日常请保持 `true`。

### 4. 签到被极验验证码风控

`v2/checkin/checkin` 现在返回：

```json
{"Data":{"RiskConf":{"BanId":2,"CaptchaType":1,
  "CaptchaURL":"https://static.geetest.com/static/tools/gt.js",
  "Gt":"4896522a2d0041cbd1a2c353225d2f5f","NewCaptcha":1,
  "SessionKey":"c3ef20b3e20b4248a9b939689a6658d4g03479929"}},"Result":0}
```

也就是**签到要过极验点选验证码**，纯 HTTP 脚本绕不过去。
现在脚本遇到风控会明确打印提示而不是假装成功：

```
⚠ 签到被风控拦截：需要极验验证码（BanId=2 CaptchaType=1 Gt=...）
```

想签到还是用手机 App 手动点一下；**领奖任务不受影响**，照常跑。

### 5. 任务语义修正

+ `IsReceived != 0` 才算已领。旧代码按 `IsFinished != 0` 跳过，
  把「已完成待领取」的奖励直接丢了
+ 同一个 `TaskId` 会在列表里出现多次（每日 8 条记录共用一个 TaskId），
  按出现次数作为提交配额，一旦返回空奖励立即停止
+ 新增 `ReadingPageTaskModule`（TaskType=300）、`ScoreDrawModule`、`CharityModule` 等新模块解析
+ 奖励统计：从奖励名里解析积分/章节卡，运行结束打印
  `本次结果 成功领奖 N 次 / 失败 N / 跳过 N，约 +N 积分 / +N 章节卡`

## 已知限制

+ **签到**：需要极验验证码，脚本只能跳过。任务领奖正常
+ **阅读页广告任务(300)**：服务端校验真实曝光，`-10003`，默认跳过
+ **游戏时长任务(104)**：依赖设备 imei 加密，多账号需多台手机的 cookie
+ **ywkey** 每月需要更新，暂无自动更新

## 破解流程参考

https://www.jianshu.com/p/58ec69e04983

QDInfo 算法：

```python
import base64
from Crypto.Cipher import DES3
key = b'0821CAAD409B84020821CAAD'
data = base64.b64decode('SO+aPyWTJ02k4C9FkkB29fACDXIsJx4pAGbhVI07D8hjHPOEsCFgpJ99gS3kYIjunO+UrcWbhPgIlUSo3XxdoisFnouWF80qfP+9nYAPZWuWE/x7ukJhxq8DEJW+n90UAoC6t3e9KFYaJ/yFFUfggDVS6xpzIkTxCCDps2WxRBcdvOXoA5I5/i3jrw8wJqw0DmbxzkSOoKB1T5VHx/VjWCoYTuW8fA5DlGMQL+4lQldYUANNM1Aarp6oD16p7Rqc9JpGyHOOnKF3tDxv8vGv0ElZszGBKKqK70o3d0OzvfmgFhyXErR92g==')
cryptor = DES3.new(key, DES3.MODE_CBC, b'00000000')
print(cryptor.decrypt(data))
```

SDKSign 算法：

```python
import base64
from Crypto.Cipher import DES3
key = b'8YV#U2Butm,VutR2B_W[*}6t'
data = base64.b64decode('fwU0VSlfsV/NtCFBjpJarbYpi9mlbLU/EDzhOVoz2RdtheX+SLpjTy8L2+gA InschgJSs1O5vbtFpSZ6+GPI8iEd6QhtwlTz8ODKLNM1r+aH0A8sY5+lP6la DPt/GpDgPvW5ZvKHiqnIqFEJHRoPYEshR2+cAq03JfcYLPvSfE7DpuHLVA2F mRtLGCdVWmTujc/5Lb+/Cmk=')
cryptor = DES3.new(key, DES3.MODE_CBC, b'01234567')
print(cryptor.decrypt(data))
```

## Todo

+ [ ] ywkey 每月需要更新，目前没有自动每月更新
+ [ ] 签到极验验证码（需接打码平台或手动）
+ [x] 修宝箱 `null` 崩溃
+ [x] 修 QDInfo 截断
+ [x] 修表单签名形态（query）
+ [x] 104 = 前往游戏中心玩游戏 10 分钟奖励 10 点币
  + 没有破解 imei 相关加密，多账号时只能使用多台手机的 cookie，否则后台不计算时长

[![pVYaMmd.jpg](https://s21.ax1x.com/2025/07/28/pVYaMmd.jpg)](https://imgse.com/i/pVYaMmd)
