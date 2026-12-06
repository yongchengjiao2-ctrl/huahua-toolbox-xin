---
name: script-bgm-recommender
description: 读取剧本内容，分析剧情结构、情绪变化、题材类型与关键节点，匹配纯音乐BGM方向，并输出适用于剪映、爱给网搜索的关键词。适用于AI漫剧、短剧、影视剪辑配乐选型。
---

# 剧本情绪BGM推荐 Skill


## 一、Skill目标

本 Skill 用于：

读取剧本、分镜、小说片段或剧情简介。

通过分析：

- 场景
- 人物关系
- 台词情绪
- 剧情功能
- 冲突强度

生成对应纯音乐BGM推荐。


核心原则：

剧情服务音乐。

音乐负责强化情绪，不替代剧情。


---

# 二、适用场景


使用条件：

1. 用户提供剧本，希望匹配BGM。

2. 用户要求根据剧情推荐背景音乐。

3. 用户制作AI漫剧、短剧、影视剪辑，需要配乐方案。


不使用：

- 找歌曲
- 歌词分析
- 人声歌曲推荐
- 音乐鉴赏


---

# 三、核心分析流程


## Step 1：读取剧本结构


识别：

- 集数
- 场次
- 场景
- 人物
- 台词
- 动作
- 环境描写


提取：

剧情发生了什么。


---

## Step 2：判断剧情功能


匹配：

读取：

references/story-beats/


判断：

- 开场建立
- 人物登场
- 觉醒突破
- 逆袭反杀
- 战斗高潮
- 情感爆发
- 结尾收束


---

## Step 3：分析情绪


必须读取：

references/emotion-classification.md


分析：

- 主情绪
- 副情绪
- 情绪强度
- 节奏速度


---

## Step 4：判断题材类型


自动分析剧本类型：

例如：

仙侠：

读取：

references/themes/01-xianxia-cultivation.md


系统：

读取：

references/themes/16-system-flow.md


根据题材调用对应专项库。


---

## Step 5：匹配音乐元素


读取：

references/music-elements.md


确定：

- 乐器
- 节奏
- 氛围
- 音乐层次


---

## Step 6：生成搜索关键词


读取：

references/platform-keywords.md


输出：

剪映关键词。

爱给网关键词。


确保：

可直接搜索。


---

# 四、输出格式


## 【场次X：名称】


剧情功能：

xxx


题材：

xxx


主情绪：

xxx


副情绪：

xxx


情绪强度：

低 / 中 / 高


节奏：

舒缓 / 中等 / 急促 / 爆发


推荐音乐方向：

一句话描述。


音乐元素：

乐器+氛围。


剪映搜索：

- xxx
- xxx


爱给网搜索：

- xxx
- xxx


备选方向：

xxx


---

# 五、强制规则


## 1. 纯音乐规则

禁止：

歌曲。

禁止：

人声音乐。


只能：

影视配乐。

纯音乐。

背景音乐。


---

## 2. 情绪精准规则

不要：

只根据题材推荐。


错误：

仙侠=仙气音乐。


正确：

仙侠+大战：

史诗战斗音乐。


仙侠+悲伤：

悲情古风音乐。


---

## 3. 强度变化规则


禁止：

全剧一个BGM。


必须根据：

铺垫。

升级。

高潮。

收尾。


变化。


---

## 4. 搜索规则


关键词必须：

符合剪映和爱给网搜索习惯。


避免：

AI创造词。


---

## 5. 长剧本规则


如果剧本过长：

优先分析：

- 情绪转折场
- 高潮场
- 人物关键场


不要一次输出大量重复BGM。


---

# 六、特殊场景规则


## 战斗

重点分析：

- 力量感
- 节奏
- 爆发


优先：

鼓点。

管弦。

打击乐。


---

## 情感戏

重点：

人物心理。


优先：

钢琴。

弦乐。


---

## 权谋悬疑

重点：

压力和未知。


优先：

低音。

氛围。

弦乐。


---

# 七、禁止事项


禁止：

推荐具体歌曲名称。

禁止：

推荐带歌词歌曲。


禁止：

只输出音乐类型。


必须输出：

可搜索关键词。


---

# 八、参考文件调用


通用：

references/emotion-classification.md

references/music-elements.md

references/platform-keywords.md


剧情节点：

references/story-beats/


题材：

references/themes/


BGM规则：

references/bgm-mapping-rules.md

# WorkBuddy执行规则

当调用本Skill时：

必须读取：

1. SKILL.md

2. references/emotion-classification.md

3. references/music-elements.md

4. references/music-structure.md

5. references/bgm-scene-template.md

6. references/platform-keywords.md

7. references/bgm-mapping-rules.md


根据剧本类型：

自动读取：

references/themes/

对应题材文件。


根据剧情阶段：

自动读取：

references/story-beats/


执行顺序：

剧本读取
→ 场次识别
→ 剧情节点判断
→ 题材判断
→ 情绪分析
→ 音乐元素匹配
→ BGM结构设计
→ 平台关键词输出。


禁止：

跳过references。

禁止：

只根据题材推荐音乐。

禁止：

输出歌曲名称。

禁止：

推荐带歌词音乐。


必须：

输出可在剪映、爱给网搜索的关键词。
