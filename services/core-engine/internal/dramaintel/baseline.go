package dramaintel

import (
	"fmt"
	"math"
	"sort"
	"time"
)

type dramaSeed struct {
	Item       DramaItem
	Curve      string  // "evergreen" | "rising" | "new_burst" | "steady" | "cooling"
	LaunchAgo  int     // days before latest baseline day when launched (0..45)
	BaseHeat   float64 // baseline daily heat in 万
	BaseViews  int64   // baseline daily views delta
	Volatility float64 // 0.04..0.16
}

type musicSeed struct {
	Item       MusicItem
	Curve      string
	LaunchAgo  int
	BaseHeat   float64
	Volatility float64
}

func baselineDramaSeeds() []dramaSeed {
	return []dramaSeed{
		// ==================== 国内短剧（覆盖热力榜 / 飙升榜 / 新剧榜 / 端原生热播榜 / 免费短剧榜）====================
		{
			Item: DramaItem{
				ID: "cn_d01", Title: "云端闪婚：顾总宠妻无度", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartHeat, ChartFreeDrama}, Platform: "红果短剧", BusinessModel: ModelIAA, ProductionType: ProdDomesticOriginal,
				Episodes: 82, AvgEpisodeSec: 95, PaywallEpisode: 0, Theme: "闪婚豪门", SubThemes: []string{"霸总甜宠", "女频情感"},
				Producer: "听花岛", Publisher: "红果短剧自制", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "evergreen", LaunchAgo: 26, BaseHeat: 862.4, BaseViews: 18500000, Volatility: 0.07,
		},
		{
			Item: DramaItem{
				ID: "cn_d02", Title: "重生八零：厂长太太带娃逆袭", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartHeat, ChartRising, ChartFreeDrama}, Platform: "红果短剧", BusinessModel: ModelIAA, ProductionType: ProdDomesticOriginal,
				Episodes: 92, AvgEpisodeSec: 112, PaywallEpisode: 0, Theme: "年代剧", SubThemes: []string{"穿越重生", "女频情感"},
				Producer: "麦芽传媒", Publisher: "番茄短剧", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "rising", LaunchAgo: 18, BaseHeat: 745.0, BaseViews: 16200000, Volatility: 0.09,
		},
		{
			Item: DramaItem{
				ID: "cn_d03", Title: "龙殿归来：隐世战神护千金", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartHeat}, Platform: "抖音小程序", BusinessModel: ModelIAP, ProductionType: ProdDomesticOriginal,
				Episodes: 88, AvgEpisodeSec: 84, PaywallEpisode: 12, Theme: "战神归来", SubThemes: []string{"男频逆袭", "复仇爽剧"},
				Producer: "九州文化", Publisher: "九州短剧", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "evergreen", LaunchAgo: 34, BaseHeat: 698.6, BaseViews: 11400000, Volatility: 0.08,
		},
		{
			Item: DramaItem{
				ID: "cn_d04", Title: "替嫁后，京圈太子爷夜夜哄", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartHeat, ChartNewRelease, ChartRising}, Platform: "抖音小程序", BusinessModel: ModelIAP, ProductionType: ProdDomesticOriginal,
				Episodes: 76, AvgEpisodeSec: 88, PaywallEpisode: 11, Theme: "霸总甜宠", SubThemes: []string{"闪婚豪门", "女频情感"},
				Producer: "听花岛", Publisher: "容量短剧", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "new_burst", LaunchAgo: 4, BaseHeat: 790.2, BaseViews: 14800000, Volatility: 0.10,
		},
		{
			Item: DramaItem{
				ID: "cn_d05", Title: "真千金回归：全家跪求我原谅", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartHeat, ChartNativeHot}, Platform: "抖音端原生", BusinessModel: ModelNative, ProductionType: ProdDomesticOriginal,
				Episodes: 68, AvgEpisodeSec: 105, PaywallEpisode: 10, Theme: "真假千金", SubThemes: []string{"复仇爽剧", "家庭伦理"},
				Producer: "于今无量", Publisher: "星芽短剧", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "evergreen", LaunchAgo: 21, BaseHeat: 642.5, BaseViews: 24600000, Volatility: 0.08,
		},
		{
			Item: DramaItem{
				ID: "cn_d06", Title: "五岁萌宝带妈咪杀疯豪门", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartHeat, ChartFreeDrama}, Platform: "番茄短剧", BusinessModel: ModelIAA, ProductionType: ProdDomesticOriginal,
				Episodes: 80, AvgEpisodeSec: 92, PaywallEpisode: 0, Theme: "萌宝复仇", SubThemes: []string{"霸总甜宠", "复仇爽剧"},
				Producer: "山海星辰", Publisher: "番茄短剧", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "steady", LaunchAgo: 25, BaseHeat: 584.1, BaseViews: 13200000, Volatility: 0.07,
		},
		{
			Item: DramaItem{
				ID: "cn_d07", Title: "破产后，我靠神级鉴宝系统封神", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartHeat, ChartRising, ChartNewRelease}, Platform: "微信小程序", BusinessModel: ModelIAP, ProductionType: ProdDomesticOriginal,
				Episodes: 104, AvgEpisodeSec: 78, PaywallEpisode: 13, Theme: "科幻系统", SubThemes: []string{"男频逆袭"},
				Producer: "点众科技", Publisher: "点众短剧", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "new_burst", LaunchAgo: 5, BaseHeat: 618.4, BaseViews: 10900000, Volatility: 0.11,
		},
		{
			Item: DramaItem{
				ID: "cn_d08", Title: "霜降深宫：庶女权谋录", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartHeat, ChartNativeHot, ChartRising}, Platform: "抖音端原生", BusinessModel: ModelNative, ProductionType: ProdDomesticOriginal,
				Episodes: 72, AvgEpisodeSec: 135, PaywallEpisode: 12, Theme: "权谋古装", SubThemes: []string{"复仇爽剧", "女频情感"},
				Producer: "听花岛", Publisher: "映宇宙", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "rising", LaunchAgo: 12, BaseHeat: 668.9, BaseViews: 26800000, Volatility: 0.09,
		},
		{
			Item: DramaItem{
				ID: "cn_d09", Title: "七日反转：失踪新娘的秘密日记", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartRising, ChartNewRelease, ChartNativeHot}, Platform: "快手星芒", BusinessModel: ModelNative, ProductionType: ProdDomesticOriginal,
				Episodes: 36, AvgEpisodeSec: 158, PaywallEpisode: 0, Theme: "悬疑反转", SubThemes: []string{"都市职场"},
				Producer: "快手星芒工作室", Publisher: "快手星芒", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "new_burst", LaunchAgo: 3, BaseHeat: 536.2, BaseViews: 21500000, Volatility: 0.12,
		},
		{
			Item: DramaItem{
				ID: "cn_d10", Title: "绝世神医下山：九个师姐宠上天", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartHeat, ChartFreeDrama}, Platform: "七猫短剧", BusinessModel: ModelIAA, ProductionType: ProdDomesticOriginal,
				Episodes: 108, AvgEpisodeSec: 72, PaywallEpisode: 0, Theme: "神医下山", SubThemes: []string{"男频逆袭"},
				Producer: "掌玩科技", Publisher: "七猫短剧", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "steady", LaunchAgo: 31, BaseHeat: 512.0, BaseViews: 11800000, Volatility: 0.06,
		},
		{
			Item: DramaItem{
				ID: "cn_d11", Title: "错爱三年：陆先生追妻火葬场", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartHeat, ChartFreeDrama}, Platform: "河马剧场", BusinessModel: ModelIAA, ProductionType: ProdDomesticOriginal,
				Episodes: 78, AvgEpisodeSec: 96, PaywallEpisode: 0, Theme: "虐恋情深", SubThemes: []string{"女频情感"},
				Producer: "点众科技", Publisher: "河马剧场", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "steady", LaunchAgo: 28, BaseHeat: 495.8, BaseViews: 10600000, Volatility: 0.07,
		},
		{
			Item: DramaItem{
				ID: "cn_d12", Title: "五十岁保洁阿姨闪婚千亿总裁", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartHeat, ChartRising, ChartFreeDrama}, Platform: "红果短剧", BusinessModel: ModelIAA, ProductionType: ProdDomesticOriginal,
				Episodes: 64, AvgEpisodeSec: 118, PaywallEpisode: 0, Theme: "银发情感", SubThemes: []string{"家庭伦理", "闪婚豪门"},
				Producer: "听花岛", Publisher: "红果短剧自制", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "rising", LaunchAgo: 15, BaseHeat: 712.3, BaseViews: 19400000, Volatility: 0.09,
		},
		{
			Item: DramaItem{
				ID: "cn_d13", Title: "穿成炮灰后我改写豪门剧本", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartHeat, ChartNewRelease}, Platform: "抖音小程序", BusinessModel: ModelIAP, ProductionType: ProdDomesticOriginal,
				Episodes: 66, AvgEpisodeSec: 86, PaywallEpisode: 10, Theme: "穿越重生", SubThemes: []string{"真假千金", "霸总甜宠"},
				Producer: "容量短剧", Publisher: "容量短剧", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "new_burst", LaunchAgo: 6, BaseHeat: 576.4, BaseViews: 9800000, Volatility: 0.10,
		},
		{
			Item: DramaItem{
				ID: "cn_d14", Title: "年夜饭掀桌：大嫂不再忍气吞声", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartNativeHot, ChartFreeDrama}, Platform: "抖音端原生", BusinessModel: ModelNative, ProductionType: ProdDomesticOriginal,
				Episodes: 54, AvgEpisodeSec: 126, PaywallEpisode: 0, Theme: "家庭伦理", SubThemes: []string{"复仇爽剧", "女频情感"},
				Producer: "麦芽传媒", Publisher: "麦芽短剧", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "evergreen", LaunchAgo: 24, BaseHeat: 548.0, BaseViews: 22300000, Volatility: 0.08,
		},
		{
			Item: DramaItem{
				ID: "cn_d15", Title: "实习生竟是集团幕后大股东", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartHeat, ChartNativeHot}, Platform: "快手小程序", BusinessModel: ModelIAP, ProductionType: ProdDomesticOriginal,
				Episodes: 58, AvgEpisodeSec: 75, PaywallEpisode: 11, Theme: "都市职场", SubThemes: []string{"男频逆袭"},
				Producer: "九州文化", Publisher: "九州短剧", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "steady", LaunchAgo: 20, BaseHeat: 468.5, BaseViews: 14100000, Volatility: 0.08,
		},
		{
			Item: DramaItem{
				ID: "cn_d16", Title: "泉州听海：非遗簪花姑娘的春天", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartNativeHot, ChartNewRelease}, Platform: "快手星芒", BusinessModel: ModelNative, ProductionType: ProdDomesticOriginal,
				Episodes: 28, AvgEpisodeSec: 195, PaywallEpisode: 0, Theme: "文旅定制", SubThemes: []string{"女频情感"},
				Producer: "花生短剧", Publisher: "快手星芒", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "new_burst", LaunchAgo: 5, BaseHeat: 382.4, BaseViews: 17900000, Volatility: 0.11,
		},
		{
			Item: DramaItem{
				ID: "cn_d17", Title: "重返高三：学霸同桌暗恋我十年", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartFreeDrama, ChartRising}, Platform: "番茄短剧", BusinessModel: ModelIAA, ProductionType: ProdDomesticOriginal,
				Episodes: 52, AvgEpisodeSec: 115, PaywallEpisode: 0, Theme: "青春校园", SubThemes: []string{"穿越重生", "霸总甜宠"},
				Producer: "山海星辰", Publisher: "番茄短剧", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "rising", LaunchAgo: 11, BaseHeat: 454.9, BaseViews: 12700000, Volatility: 0.09,
		},
		{
			Item: DramaItem{
				ID: "cn_d18", Title: "村口王大爷的电商暴富记", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartNativeHot, ChartFreeDrama}, Platform: "快手星芒", BusinessModel: ModelNative, ProductionType: ProdDomesticOriginal,
				Episodes: 42, AvgEpisodeSec: 142, PaywallEpisode: 0, Theme: "乡村喜剧", SubThemes: []string{"男频逆袭"},
				Producer: "快手星芒工作室", Publisher: "快手星芒", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "steady", LaunchAgo: 19, BaseHeat: 396.2, BaseViews: 18600000, Volatility: 0.08,
		},
		{
			Item: DramaItem{
				ID: "cn_d19", Title: "外卖出奇遇：首富千金倒追我", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartHeat}, Platform: "微信小程序", BusinessModel: ModelIAP, ProductionType: ProdDomesticOriginal,
				Episodes: 96, AvgEpisodeSec: 64, PaywallEpisode: 12, Theme: "男频逆袭", SubThemes: []string{"都市职场"},
				Producer: "中文在线", Publisher: "中文在线", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "cooling", LaunchAgo: 38, BaseHeat: 442.0, BaseViews: 8400000, Volatility: 0.07,
		},
		{
			Item: DramaItem{
				ID: "cn_d20", Title: "离婚后我成顶流女总裁，前夫悔哭", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartHeat, ChartFreeDrama}, Platform: "红果短剧", BusinessModel: ModelIAA, ProductionType: ProdDomesticOriginal,
				Episodes: 74, AvgEpisodeSec: 98, PaywallEpisode: 0, Theme: "女频情感", SubThemes: []string{"复仇爽剧", "都市职场"},
				Producer: "于今无量", Publisher: "红果短剧自制", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "evergreen", LaunchAgo: 23, BaseHeat: 608.7, BaseViews: 15100000, Volatility: 0.07,
		},
		{
			Item: DramaItem{
				ID: "cn_d21", Title: "复仇女王：夺回属于我的一切", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartHeat, ChartRising, ChartNewRelease}, Platform: "抖音小程序", BusinessModel: ModelIAP, ProductionType: ProdDomesticOriginal,
				Episodes: 62, AvgEpisodeSec: 56, PaywallEpisode: 9, Theme: "复仇爽剧", SubThemes: []string{"真假千金", "悬疑反转"},
				Producer: "麦芽传媒", Publisher: "麦芽短剧", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "new_burst", LaunchAgo: 4, BaseHeat: 685.5, BaseViews: 13900000, Volatility: 0.11,
		},
		{
			Item: DramaItem{
				ID: "cn_d22", Title: "一分钟反转：豪门暗战二十四小时", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartNativeHot, ChartRising}, Platform: "抖音端原生", BusinessModel: ModelNative, ProductionType: ProdDomesticOriginal,
				Episodes: 48, AvgEpisodeSec: 54, PaywallEpisode: 8, Theme: "悬疑反转", SubThemes: []string{"复仇爽剧"},
				Producer: "容量短剧", Publisher: "星芽短剧", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "rising", LaunchAgo: 9, BaseHeat: 528.3, BaseViews: 20400000, Volatility: 0.10,
		},
		{
			Item: DramaItem{
				ID: "cn_d23", Title: "长乐安宁：嫡女凤鸣天下", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartFreeDrama, ChartHeat}, Platform: "河马剧场", BusinessModel: ModelIAA, ProductionType: ProdDomesticOriginal,
				Episodes: 102, AvgEpisodeSec: 124, PaywallEpisode: 0, Theme: "权谋古装", SubThemes: []string{"穿越重生"},
				Producer: "掌玩科技", Publisher: "河马剧场", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "steady", LaunchAgo: 29, BaseHeat: 472.6, BaseViews: 9700000, Volatility: 0.06,
		},
		{
			Item: DramaItem{
				ID: "cn_d24", Title: "江南烟雨：古镇非遗守艺人", Market: MarketDomestic, Region: "中国大陆", Language: "中文",
				ChartTypes: []ChartType{ChartNativeHot}, Platform: "抖音端原生", BusinessModel: ModelNative, ProductionType: ProdDomesticOriginal,
				Episodes: 32, AvgEpisodeSec: 205, PaywallEpisode: 0, Theme: "文旅定制", SubThemes: []string{"年代剧"},
				Producer: "花生短剧", Publisher: "映宇宙", SourceName: "剧查查综合榜单基线", SourceURL: "https://dataeye.com",
			},
			Curve: "steady", LaunchAgo: 17, BaseHeat: 348.2, BaseViews: 14500000, Volatility: 0.07,
		},

		// ==================== 海外短剧（覆盖全部 9 大出海平台、本土剧/译制剧、多语种）====================
		{
			Item: DramaItem{
				ID: "os_d01", Title: "禁忌阿尔法的宿命新娘", OriginalTitle: "Fated to My Forbidden Alpha",
				Market: MarketOverseas, Region: "北美", Language: "英语",
				ChartTypes: []ChartType{ChartOverseas, ChartRising}, Platform: "ReelShort", BusinessModel: ModelIAP, ProductionType: ProdOverseasLocal,
				Episodes: 62, AvgEpisodeSec: 82, PaywallEpisode: 10, Theme: "狼人吸血鬼", SubThemes: []string{"虐恋情深", "霸总甜宠"},
				Producer: "Crazy Maple Studio", Publisher: "ReelShort", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=Fated%20to%20My%20Forbidden%20Alpha",
			},
			Curve: "evergreen", LaunchAgo: 28, BaseHeat: 814.6, BaseViews: 17200000, Volatility: 0.08,
		},
		{
			Item: DramaItem{
				ID: "os_d02", Title: "亿万总裁的双面婚姻", OriginalTitle: "The Double Life of My Billionaire Husband",
				Market: MarketOverseas, Region: "北美", Language: "英语",
				ChartTypes: []ChartType{ChartOverseas}, Platform: "ReelShort", BusinessModel: ModelIAP, ProductionType: ProdOverseasLocal,
				Episodes: 58, AvgEpisodeSec: 76, PaywallEpisode: 9, Theme: "闪婚豪门", SubThemes: []string{"霸总甜宠", "复仇爽剧"},
				Producer: "Crazy Maple Studio", Publisher: "ReelShort", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=The%20Double%20Life%20of%20My%20Billionaire%20Husband",
			},
			Curve: "evergreen", LaunchAgo: 35, BaseHeat: 768.2, BaseViews: 15800000, Volatility: 0.07,
		},
		{
			Item: DramaItem{
				ID: "os_d03", Title: "离婚后，我是继承百亿的真千金", OriginalTitle: "I Am the Secret Heiress After Divorce",
				Market: MarketOverseas, Region: "北美", Language: "英语",
				ChartTypes: []ChartType{ChartOverseas, ChartRising, ChartNewRelease}, Platform: "DramaBox", BusinessModel: ModelIAP, ProductionType: ProdOverseasLocal,
				Episodes: 72, AvgEpisodeSec: 86, PaywallEpisode: 11, Theme: "真假千金", SubThemes: []string{"复仇爽剧", "女频情感"},
				Producer: "StoryMatrix Studio", Publisher: "DramaBox", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=I%20Am%20the%20Secret%20Heiress%20After%20Divorce",
			},
			Curve: "new_burst", LaunchAgo: 5, BaseHeat: 742.5, BaseViews: 14900000, Volatility: 0.10,
		},
		{
			Item: DramaItem{
				ID: "os_d04", Title: "背叛之后：复仇玫瑰归来", OriginalTitle: "Reborn to Claim My Crown",
				Market: MarketOverseas, Region: "北美", Language: "英语",
				ChartTypes: []ChartType{ChartOverseas, ChartRising}, Platform: "ShortMax", BusinessModel: ModelIAP, ProductionType: ProdOverseasLocal,
				Episodes: 68, AvgEpisodeSec: 92, PaywallEpisode: 10, Theme: "复仇爽剧", SubThemes: []string{"穿越重生", "女频情感"},
				Producer: "九州海外制作", Publisher: "ShortMax", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=Reborn%20to%20Claim%20My%20Crown",
			},
			Curve: "rising", LaunchAgo: 14, BaseHeat: 654.8, BaseViews: 12600000, Volatility: 0.09,
		},
		{
			Item: DramaItem{
				ID: "os_d05", Title: "黑手党教父的契约新娘", OriginalTitle: "Bound to the Ruthless Mafia Boss",
				Market: MarketOverseas, Region: "欧洲", Language: "英语",
				ChartTypes: []ChartType{ChartOverseas, ChartNewRelease}, Platform: "NetShort", BusinessModel: ModelIAP, ProductionType: ProdOverseasLocal,
				Episodes: 56, AvgEpisodeSec: 74, PaywallEpisode: 8, Theme: "霸总甜宠", SubThemes: []string{"悬疑反转", "虐恋情深"},
				Producer: "麦芽海外团队", Publisher: "NetShort", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=Bound%20to%20the%20Ruthless%20Mafia%20Boss",
			},
			Curve: "new_burst", LaunchAgo: 4, BaseHeat: 628.4, BaseViews: 11900000, Volatility: 0.11,
		},
		{
			Item: DramaItem{
				ID: "os_d06", Title: "被退婚后，我嫁给了华尔街之狼", OriginalTitle: "Snatched by the Billionaire CEO",
				Market: MarketOverseas, Region: "北美", Language: "英语",
				ChartTypes: []ChartType{ChartOverseas}, Platform: "FlexTV", BusinessModel: ModelIAP, ProductionType: ProdOverseasLocal,
				Episodes: 64, AvgEpisodeSec: 85, PaywallEpisode: 10, Theme: "闪婚豪门", SubThemes: []string{"都市职场"},
				Producer: "Mega Matrix Studio", Publisher: "FlexTV", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=Snatched%20by%20the%20Billionaire%20CEO",
			},
			Curve: "steady", LaunchAgo: 22, BaseHeat: 518.0, BaseViews: 9200000, Volatility: 0.07,
		},
		{
			Item: DramaItem{
				ID: "os_d07", Title: "血族亲王的秘密恋人", OriginalTitle: "Blood Moon: The Vampire King's Bride",
				Market: MarketOverseas, Region: "欧洲", Language: "英语",
				ChartTypes: []ChartType{ChartOverseas, ChartRising}, Platform: "GoodShort", BusinessModel: ModelIAP, ProductionType: ProdOverseasLocal,
				Episodes: 54, AvgEpisodeSec: 88, PaywallEpisode: 9, Theme: "狼人吸血鬼", SubThemes: []string{"虐恋情深"},
				Producer: "新阅时代海外", Publisher: "GoodShort", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=Blood%20Moon%3A%20The%20Vampire%20King%27s%20Bride",
			},
			Curve: "rising", LaunchAgo: 13, BaseHeat: 544.3, BaseViews: 10100000, Volatility: 0.09,
		},
		{
			Item: DramaItem{
				ID: "os_d08", Title: "东京财阀的秘密契约妻", OriginalTitle: "東京御曹司の秘密の契約妻",
				Market: MarketOverseas, Region: "日韩", Language: "日语",
				ChartTypes: []ChartType{ChartOverseas, ChartNewRelease, ChartRising}, Platform: "DramaBox", BusinessModel: ModelIAP, ProductionType: ProdOverseasLocal,
				Episodes: 60, AvgEpisodeSec: 94, PaywallEpisode: 10, Theme: "虐恋情深", SubThemes: []string{"闪婚豪门", "都市职场"},
				Producer: "StoryMatrix Japan", Publisher: "DramaBox", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=%E6%9D%B1%E4%BA%AC%E5%BE%A1%E6%9B%B9%E5%8F%B8%E3%81%AE%E7%A7%98%E5%AF%86%E3%81%AE%E5%A5%91%E7%B4%84%E5%A6%BB",
			},
			Curve: "new_burst", LaunchAgo: 6, BaseHeat: 592.7, BaseViews: 11200000, Volatility: 0.10,
		},
		{
			Item: DramaItem{
				ID: "os_d09", Title: "首尔财阀小女儿的复仇法则", OriginalTitle: "재벌가 막내딸의 복수 법칙",
				Market: MarketOverseas, Region: "日韩", Language: "韩语",
				ChartTypes: []ChartType{ChartOverseas, ChartRising}, Platform: "KalosTV", BusinessModel: ModelIAP, ProductionType: ProdOverseasLocal,
				Episodes: 50, AvgEpisodeSec: 102, PaywallEpisode: 8, Theme: "复仇爽剧", SubThemes: []string{"真假千金", "悬疑反转"},
				Producer: "Kalos Seoul Studio", Publisher: "KalosTV", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=%EC%9E%AC%EB%B2%8C%EA%B0%80%20%EB%A7%89%EB%82%B4%EB%94%B8%EC%9D%98%20%EB%B3%B5%EC%88%98%20%EB%B2%95%EC%B9%99",
			},
			Curve: "rising", LaunchAgo: 10, BaseHeat: 512.4, BaseViews: 9600000, Volatility: 0.09,
		},
		{
			Item: DramaItem{
				ID: "os_d10", Title: "曼谷豪门真假千金（译制版）", OriginalTitle: "สลับร่างทายาทพันล้าน",
				Market: MarketOverseas, Region: "东南亚", Language: "泰语",
				ChartTypes: []ChartType{ChartOverseas}, Platform: "DramaBox", BusinessModel: ModelIAP, ProductionType: ProdOverseasDubbed,
				Episodes: 84, AvgEpisodeSec: 90, PaywallEpisode: 12, Theme: "真假千金", SubThemes: []string{"家庭伦理"},
				Producer: "点众海外译制", Publisher: "DramaBox", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=%E0%B8%AA%E0%B8%A5%E0%B8%B1%E0%B8%9A%E0%B8%A3%E0%B9%88%E0%B8%B2%E0%B8%87%E0%B8%97%E0%B8%B2%E0%B8%A2%E0%B8%B2%E0%B8%97%E0%B8%9E%E0%B8%B1%E0%B8%99%E0%B8%A5%E0%B9%89%E0%B8%B2%E0%B8%99",
			},
			Curve: "steady", LaunchAgo: 25, BaseHeat: 468.2, BaseViews: 9100000, Volatility: 0.08,
		},
		{
			Item: DramaItem{
				ID: "os_d11", Title: "雅加达战神赘婿（译制版）", OriginalTitle: "Menantu Dewa Perang Jakarta",
				Market: MarketOverseas, Region: "东南亚", Language: "印尼语",
				ChartTypes: []ChartType{ChartOverseas}, Platform: "ShortMax", BusinessModel: ModelIAP, ProductionType: ProdOverseasDubbed,
				Episodes: 94, AvgEpisodeSec: 78, PaywallEpisode: 12, Theme: "战神归来", SubThemes: []string{"男频逆袭"},
				Producer: "九州海外制作", Publisher: "ShortMax", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=Menantu%20Dewa%20Perang%20Jakarta",
			},
			Curve: "evergreen", LaunchAgo: 27, BaseHeat: 486.5, BaseViews: 9500000, Volatility: 0.07,
		},
		{
			Item: DramaItem{
				ID: "os_d12", Title: "拉美豪门复仇玫瑰", OriginalTitle: "La Rosa de la Venganza",
				Market: MarketOverseas, Region: "拉美", Language: "西语",
				ChartTypes: []ChartType{ChartOverseas, ChartRising}, Platform: "FlickReels", BusinessModel: ModelIAP, ProductionType: ProdOverseasDubbed,
				Episodes: 76, AvgEpisodeSec: 84, PaywallEpisode: 10, Theme: "家庭伦理", SubThemes: []string{"虐恋情深", "复仇爽剧"},
				Producer: "FlickReels LatAm", Publisher: "FlickReels", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=La%20Rosa%20de%20la%20Venganza",
			},
			Curve: "rising", LaunchAgo: 12, BaseHeat: 534.1, BaseViews: 10400000, Volatility: 0.10,
		},
		{
			Item: DramaItem{
				ID: "os_d13", Title: "圣保罗亿万继承人与萌宝", OriginalTitle: "O Herdeiro Bilionário e o Bebê",
				Market: MarketOverseas, Region: "拉美", Language: "葡语",
				ChartTypes: []ChartType{ChartOverseas, ChartNewRelease}, Platform: "MoboReels", BusinessModel: ModelIAP, ProductionType: ProdOverseasDubbed,
				Episodes: 70, AvgEpisodeSec: 80, PaywallEpisode: 9, Theme: "萌宝复仇", SubThemes: []string{"闪婚豪门", "霸总甜宠"},
				Producer: "畅读海外译制", Publisher: "MoboReels", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=O%20Herdeiro%20Bilion%C3%A1rio%20e%20o%20Beb%C3%AA",
			},
			Curve: "new_burst", LaunchAgo: 5, BaseHeat: 462.8, BaseViews: 8700000, Volatility: 0.11,
		},
		{
			Item: DramaItem{
				ID: "os_d14", Title: "华尔街弃妇的百亿反击", OriginalTitle: "Never Divorce a Secret Billionaire Heiress",
				Market: MarketOverseas, Region: "北美", Language: "英语",
				ChartTypes: []ChartType{ChartOverseas}, Platform: "NetShort", BusinessModel: ModelIAP, ProductionType: ProdOverseasLocal,
				Episodes: 66, AvgEpisodeSec: 68, PaywallEpisode: 10, Theme: "女频情感", SubThemes: []string{"复仇爽剧", "闪婚豪门"},
				Producer: "麦芽海外团队", Publisher: "NetShort", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=Never%20Divorce%20a%20Secret%20Billionaire%20Heiress",
			},
			Curve: "steady", LaunchAgo: 21, BaseHeat: 558.4, BaseViews: 10800000, Volatility: 0.08,
		},
		{
			Item: DramaItem{
				ID: "os_d15", Title: "绝命医神在纽约（译制版）", OriginalTitle: "Miracle Doctor in Manhattan",
				Market: MarketOverseas, Region: "北美", Language: "英语",
				ChartTypes: []ChartType{ChartOverseas}, Platform: "FlexTV", BusinessModel: ModelIAP, ProductionType: ProdOverseasDubbed,
				Episodes: 86, AvgEpisodeSec: 58, PaywallEpisode: 11, Theme: "神医下山", SubThemes: []string{"男频逆袭"},
				Producer: "Mega Matrix Studio", Publisher: "FlexTV", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=Miracle%20Doctor%20in%20Manhattan",
			},
			Curve: "cooling", LaunchAgo: 33, BaseHeat: 394.6, BaseViews: 7200000, Volatility: 0.07,
		},
		{
			Item: DramaItem{
				ID: "os_d16", Title: "校园女王的秘密身份", OriginalTitle: "Queen of Campus: Secret Tycoon",
				Market: MarketOverseas, Region: "欧洲", Language: "英语",
				ChartTypes: []ChartType{ChartOverseas, ChartNewRelease}, Platform: "GoodShort", BusinessModel: ModelIAP, ProductionType: ProdOverseasLocal,
				Episodes: 38, AvgEpisodeSec: 110, PaywallEpisode: 7, Theme: "青春校园", SubThemes: []string{"霸总甜宠"},
				Producer: "新阅时代海外", Publisher: "GoodShort", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=Queen%20of%20Campus%3A%20Secret%20Tycoon",
			},
			Curve: "new_burst", LaunchAgo: 3, BaseHeat: 428.0, BaseViews: 7900000, Volatility: 0.10,
		},
		{
			Item: DramaItem{
				ID: "os_d17", Title: "重返1995：矽谷女大亨（译制版）", OriginalTitle: "Back to 1995: Silicon Valley Queen",
				Market: MarketOverseas, Region: "北美", Language: "英语",
				ChartTypes: []ChartType{ChartOverseas, ChartRising}, Platform: "KalosTV", BusinessModel: ModelIAP, ProductionType: ProdOverseasDubbed,
				Episodes: 60, AvgEpisodeSec: 128, PaywallEpisode: 10, Theme: "穿越重生", SubThemes: []string{"年代剧", "都市职场"},
				Producer: "Kalos Seoul Studio", Publisher: "KalosTV", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=Back%20to%201995%3A%20Silicon%20Valley%20Queen",
			},
			Curve: "rising", LaunchAgo: 9, BaseHeat: 478.9, BaseViews: 8900000, Volatility: 0.09,
		},
		{
			Item: DramaItem{
				ID: "os_d18", Title: "伦敦庄园暗影：致命遗嘱", OriginalTitle: "Shadows of Kensington Manor",
				Market: MarketOverseas, Region: "欧洲", Language: "英语",
				ChartTypes: []ChartType{ChartOverseas}, Platform: "FlickReels", BusinessModel: ModelIAP, ProductionType: ProdOverseasLocal,
				Episodes: 46, AvgEpisodeSec: 162, PaywallEpisode: 8, Theme: "悬疑反转", SubThemes: []string{"家庭伦理"},
				Producer: "FlickReels LatAm", Publisher: "FlickReels", SourceName: "剧查查海外榜基线", SourceURL: "https://www.tiktok.com/search/video?q=Shadows%20of%20Kensington%20Manor",
			},
			Curve: "steady", LaunchAgo: 18, BaseHeat: 412.7, BaseViews: 7600000, Volatility: 0.08,
		},
	}
}

func baselineMusicSeeds() []musicSeed {
	return []musicSeed{
		// ==================== 国内爆款短剧音乐（4大情绪分类 + 商用免版权/发行曲全覆盖）====================
		{
			Item: MusicItem{
				ID: "cn_m01", Title: "龙吟破阵·史诗重鼓卡点版", Artist: "曲多多短剧工坊", Market: MarketDomestic, Language: "纯音乐",
				SourcePlatform: "曲多多短剧库", MoodCategory: MoodReverseEpic,
				PlotScenes: []string{"亮明身份", "扇巴掌反转", "绝地反击", "豪门撑腰"},
				DropHookHint: "0:12 铜管骤停 + 0:14 低音重鼓砸拍，精准卡主角亮出黑卡/军令瞬间",
				BPM: 132, DurationSec: 118, CommercialSafe: true,
				LinkedDramas: []string{"龙殿归来：隐世战神护千金", "复仇女王：夺回属于我的一切"},
				PreviewURL: "https://music.example.invalid/preview/cn_m01", SourceName: "短剧热门配乐日更基线",
			},
			Curve: "evergreen", LaunchAgo: 28, BaseHeat: 642.5, Volatility: 0.07,
		},
		{
			Item: MusicItem{
				ID: "cn_m02", Title: "王者降临（国风电音DJ卡点）", Artist: "星芒配乐组", Market: MarketDomestic, Language: "中文",
				SourcePlatform: "抖音热歌榜", MoodCategory: MoodReverseEpic,
				PlotScenes: []string{"身份揭晓", "当众打脸", "逆袭封神"},
				DropHookHint: "0:09 唢呐采样切入电子重低音，适合前3秒强钩子与结尾爽点爆发",
				BPM: 136, DurationSec: 146, CommercialSafe: false,
				LinkedDramas: []string{"破产后，我靠神级鉴宝系统封神", "实习生竟是集团幕后大股东"},
				PreviewURL: "https://music.example.invalid/preview/cn_m02", SourceName: "短剧热门配乐日更基线",
			},
			Curve: "rising", LaunchAgo: 10, BaseHeat: 718.2, Volatility: 0.09,
		},
		{
			Item: MusicItem{
				ID: "cn_m03", Title: "暗潮脉冲·低音弦乐压迫", Artist: "剪映短剧音效库", Market: MarketDomestic, Language: "纯音乐",
				SourcePlatform: "剪映热门配乐", MoodCategory: MoodSuspenseTwist,
				PlotScenes: []string{"发现阴谋", "黑化眼神", "遗嘱反转", "真假千金对峙"},
				DropHookHint: "0:06 秒针滴答声叠加低频弦乐上行，0:18 戛然而止留白切入惊人台词",
				BPM: 102, DurationSec: 105, CommercialSafe: true,
				LinkedDramas: []string{"七日反转：失踪新娘的秘密日记", "一分钟反转：豪门暗战二十四小时"},
				PreviewURL: "https://music.example.invalid/preview/cn_m03", SourceName: "短剧热门配乐日更基线",
			},
			Curve: "rising", LaunchAgo: 12, BaseHeat: 564.8, Volatility: 0.09,
		},
		{
			Item: MusicItem{
				ID: "cn_m04", Title: "深宫暗影·古风悬疑变奏", Artist: "曲多多短剧工坊", Market: MarketDomestic, Language: "纯音乐",
				SourcePlatform: "曲多多短剧库", MoodCategory: MoodSuspenseTwist,
				PlotScenes: []string{"朝堂博弈", "投毒伏笔", "暗中布局"},
				DropHookHint: "0:10 古筝拨弦转暗黑低音提琴，适配古装权谋局中局揭秘",
				BPM: 96, DurationSec: 132, CommercialSafe: true,
				LinkedDramas: []string{"霜降深宫：庶女权谋录", "长乐安宁：嫡女凤鸣天下"},
				PreviewURL: "https://music.example.invalid/preview/cn_m04", SourceName: "短剧热门配乐日更基线",
			},
			Curve: "evergreen", LaunchAgo: 24, BaseHeat: 486.0, Volatility: 0.07,
		},
		{
			Item: MusicItem{
				ID: "cn_m05", Title: "雨落无声（追妻虐心钢琴版）", Artist: "林澈", Market: MarketDomestic, Language: "中文",
				SourcePlatform: "汽水音乐飙升榜", MoodCategory: MoodEmotionalTear,
				PlotScenes: []string{"离婚签字", "误会决裂", "雨中痛哭", "追妻火葬场"},
				DropHookHint: "0:19 钢琴独奏切入女声副歌泪点，精准适配男主后悔追赶慢镜头",
				BPM: 72, DurationSec: 198, CommercialSafe: false,
				LinkedDramas: []string{"错爱三年：陆先生追妻火葬场", "离婚后我成顶流女总裁，前夫悔哭"},
				PreviewURL: "https://music.example.invalid/preview/cn_m05", SourceName: "短剧热门配乐日更基线",
			},
			Curve: "evergreen", LaunchAgo: 30, BaseHeat: 694.4, Volatility: 0.07,
		},
		{
			Item: MusicItem{
				ID: "cn_m06", Title: "旧时光的信·年代温情弦乐", Artist: "剪映热门配乐库", Market: MarketDomestic, Language: "纯音乐",
				SourcePlatform: "剪映热门配乐", MoodCategory: MoodEmotionalTear,
				PlotScenes: []string{"年代奋斗", "母女相认", "银发守护", "和解落泪"},
				DropHookHint: "0:16 大提琴温暖铺底，适合年代剧与银发情感高光催泪片段",
				BPM: 78, DurationSec: 124, CommercialSafe: true,
				LinkedDramas: []string{"重生八零：厂长太太带娃逆袭", "五十岁保洁阿姨闪婚千亿总裁"},
				PreviewURL: "https://music.example.invalid/preview/cn_m06", SourceName: "短剧热门配乐日更基线",
			},
			Curve: "rising", LaunchAgo: 15, BaseHeat: 572.3, Volatility: 0.08,
		},
		{
			Item: MusicItem{
				ID: "cn_m07", Title: "心动信号·轻甜卡点节拍", Artist: "苏糖", Market: MarketDomestic, Language: "中文",
				SourcePlatform: "抖音热歌榜", MoodCategory: MoodSweetComedy,
				PlotScenes: []string{"霸总护妻", "契约领证", "甜蜜壁咚", "萌宝神助攻"},
				DropHookHint: "0:05 响指+轻快吉他入拍，适合闪婚甜宠撒糖和萌宝反差金句",
				BPM: 118, DurationSec: 164, CommercialSafe: false,
				LinkedDramas: []string{"云端闪婚：顾总宠妻无度", "替嫁后，京圈太子爷夜夜哄"},
				PreviewURL: "https://music.example.invalid/preview/cn_m07", SourceName: "短剧热门配乐日更基线",
			},
			Curve: "new_burst", LaunchAgo: 5, BaseHeat: 658.9, Volatility: 0.10,
		},
		{
			Item: MusicItem{
				ID: "cn_m08", Title: "沙雕反转·诙谐拨弦变奏", Artist: "剪映热门配乐库", Market: MarketDomestic, Language: "纯音乐",
				SourcePlatform: "剪映热门配乐", MoodCategory: MoodSweetComedy,
				PlotScenes: []string{"反差社死", "乡村喜剧", "萌宝拆台", "轻松转场"},
				DropHookHint: "0:03 俏皮拨弦+滑音音效，适配喜剧包袱与轻快开场钩子",
				BPM: 124, DurationSec: 92, CommercialSafe: true,
				LinkedDramas: []string{"村口王大爷的电商暴富记", "五岁萌宝带妈咪杀疯豪门"},
				PreviewURL: "https://music.example.invalid/preview/cn_m08", SourceName: "短剧热门配乐日更基线",
			},
			Curve: "steady", LaunchAgo: 22, BaseHeat: 448.6, Volatility: 0.07,
		},
		{
			Item: MusicItem{
				ID: "cn_m09", Title: "掀桌时刻·强节奏女频反杀", Artist: "曲多多短剧工坊", Market: MarketDomestic, Language: "纯音乐",
				SourcePlatform: "曲多多短剧库", MoodCategory: MoodReverseEpic,
				PlotScenes: []string{"年夜饭掀桌", "撕破绿茶伪装", "夺回家产"},
				DropHookHint: "0:11 玻璃碎裂过渡+电吉他骤起，极强爽感打脸卡点",
				BPM: 130, DurationSec: 112, CommercialSafe: true,
				LinkedDramas: []string{"真千金回归：全家跪求我原谅", "年夜饭掀桌：大嫂不再忍气吞声"},
				PreviewURL: "https://music.example.invalid/preview/cn_m09", SourceName: "短剧热门配乐日更基线",
			},
			Curve: "new_burst", LaunchAgo: 4, BaseHeat: 612.7, Volatility: 0.10,
		},
		{
			Item: MusicItem{
				ID: "cn_m10", Title: "晚风里的校服（青春回忆版）", Artist: "顾安", Market: MarketDomestic, Language: "中文",
				SourcePlatform: "汽水音乐飙升榜", MoodCategory: MoodEmotionalTear,
				PlotScenes: []string{"校园重逢", "暗恋告白", "回忆杀"},
				DropHookHint: "0:14 清澈吉他转温暖鼓点，适合校园与文旅治愈镜头",
				BPM: 84, DurationSec: 186, CommercialSafe: false,
				LinkedDramas: []string{"重返高三：学霸同桌暗恋我十年", "泉州听海：非遗簪花姑娘的春天"},
				PreviewURL: "https://music.example.invalid/preview/cn_m10", SourceName: "短剧热门配乐日更基线",
			},
			Curve: "rising", LaunchAgo: 9, BaseHeat: 432.1, Volatility: 0.09,
		},
		{
			Item: MusicItem{
				ID: "cn_m11", Title: "红毯女王·高冷气场出场", Artist: "剪映热门配乐库", Market: MarketDomestic, Language: "纯音乐",
				SourcePlatform: "剪映热门配乐", MoodCategory: MoodReverseEpic,
				PlotScenes: []string{"礼服惊艳亮相", "豪门宴会压轴", "前夫后悔"},
				DropHookHint: "0:08 重拍合成器贝斯推进，精准卡慢镜头推门出场",
				BPM: 122, DurationSec: 108, CommercialSafe: true,
				LinkedDramas: []string{"离婚后我成顶流女总裁，前夫悔哭", "穿成炮灰后我改写豪门剧本"},
				PreviewURL: "https://music.example.invalid/preview/cn_m11", SourceName: "短剧热门配乐日更基线",
			},
			Curve: "steady", LaunchAgo: 19, BaseHeat: 518.4, Volatility: 0.08,
		},
		{
			Item: MusicItem{
				ID: "cn_m12", Title: "真相逼近·密室心跳倒计时", Artist: "曲多多短剧工坊", Market: MarketDomestic, Language: "纯音乐",
				SourcePlatform: "曲多多短剧库", MoodCategory: MoodSuspenseTwist,
				PlotScenes: []string{"证据曝光", "反派慌乱", "结局大反转"},
				DropHookHint: "0:07 低沉心跳鼓点逐拍加速，0:21 骤停接关键反转台词",
				BPM: 108, DurationSec: 96, CommercialSafe: true,
				LinkedDramas: []string{"七日反转：失踪新娘的秘密日记", "一分钟反转：豪门暗战二十四小时"},
				PreviewURL: "https://music.example.invalid/preview/cn_m12", SourceName: "短剧热门配乐日更基线",
			},
			Curve: "new_burst", LaunchAgo: 3, BaseHeat: 492.5, Volatility: 0.11,
		},

		// ==================== 海外爆款短剧音乐（TikTok Creative Center / Spotify Viral / Apple Music Top）====================
		{
			Item: MusicItem{
				ID: "os_m01", Title: "Crown of Vengeance (Epic Bass Drop)", Artist: "TikTok CML Studio", Market: MarketOverseas, Language: "纯音乐",
				SourcePlatform: "TikTok Creative Center", MoodCategory: MoodReverseEpic,
				PlotScenes: []string{"亿万千金掉马", "宴会霸气反杀", "前夫下跪求饶"},
				DropHookHint: "0:11 Riser 骤升 + 0:13 808 重低音落拍，欧美短剧前5秒强转折首选",
				BPM: 134, DurationSec: 115, CommercialSafe: true,
				LinkedDramas: []string{"离婚后，我是继承百亿的真千金", "背叛之后：复仇玫瑰归来"},
				PreviewURL: "https://music.example.invalid/preview/os_m01", SourceName: "海外短剧热歌日更基线",
			},
			Curve: "evergreen", LaunchAgo: 26, BaseHeat: 742.8, Volatility: 0.08,
		},
		{
			Item: MusicItem{
				ID: "os_m02", Title: "Midnight Alpha (Dark Cinematic Pulse)", Artist: "Nocturne Beats", Market: MarketOverseas, Language: "英语",
				SourcePlatform: "Spotify Viral", MoodCategory: MoodSuspenseTwist,
				PlotScenes: []string{"狼人变身", "血族庄园初遇", "黑手党危险逼近"},
				DropHookHint: "0:09 暗黑合成器+弦乐低鸣，适配欧美狼人/吸血鬼与黑帮题材张力镜头",
				BPM: 104, DurationSec: 152, CommercialSafe: false,
				LinkedDramas: []string{"禁忌阿尔法的宿命新娘", "血族亲王的秘密恋人", "黑手党教父的契约新娘"},
				PreviewURL: "https://music.example.invalid/preview/os_m02", SourceName: "海外短剧热歌日更基线",
			},
			Curve: "evergreen", LaunchAgo: 30, BaseHeat: 698.4, Volatility: 0.08,
		},
		{
			Item: MusicItem{
				ID: "os_m03", Title: "Glass Heart in Rain (Piano Ballad)", Artist: "Clara Vance", Market: MarketOverseas, Language: "英语",
				SourcePlatform: "Apple Music Top", MoodCategory: MoodEmotionalTear,
				PlotScenes: []string{"豪门误会分手", "流产/病危虐心", "机场追爱"},
				DropHookHint: "0:20 细腻钢琴转高音女声，欧美虐恋/离婚后悔卡点完播率极高",
				BPM: 70, DurationSec: 194, CommercialSafe: false,
				LinkedDramas: []string{"亿万总裁的双面婚姻", "华尔街弃妇的百亿反击"},
				PreviewURL: "https://music.example.invalid/preview/os_m03", SourceName: "海外短剧热歌日更基线",
			},
			Curve: "steady", LaunchAgo: 24, BaseHeat: 612.0, Volatility: 0.07,
		},
		{
			Item: MusicItem{
				ID: "os_m04", Title: "Champagne Kisses (Upbeat Pop Loop)", Artist: "TikTok CML Studio", Market: MarketOverseas, Language: "纯音乐",
				SourcePlatform: "TikTok Creative Center", MoodCategory: MoodSweetComedy,
				PlotScenes: []string{"契约甜宠撒糖", "豪门萌宝助攻", "校园反差心动"},
				DropHookHint: "0:06 轻快迪斯科贝斯切入，免版权商用 CML 合规，投流素材无版权风险",
				BPM: 120, DurationSec: 98, CommercialSafe: true,
				LinkedDramas: []string{"被退婚后，我嫁给了华尔街之狼", "校园女王的秘密身份"},
				PreviewURL: "https://music.example.invalid/preview/os_m04", SourceName: "海外短剧热歌日更基线",
			},
			Curve: "rising", LaunchAgo: 11, BaseHeat: 576.5, Volatility: 0.09,
		},
		{
			Item: MusicItem{
				ID: "os_m05", Title: "Billionaire Walk (Phonk Boss Edit)", Artist: "Kairo Drift", Market: MarketOverseas, Language: "纯音乐",
				SourcePlatform: "Spotify Viral", MoodCategory: MoodReverseEpic,
				PlotScenes: []string{"私人飞机接驾", "百亿继承人亮身份", "反派当场石化"},
				DropHookHint: "0:08 Phonk 牛铃强节拍爆发，TikTok 投流切片点赞转化率极高",
				BPM: 138, DurationSec: 126, CommercialSafe: false,
				LinkedDramas: []string{"离婚后，我是继承百亿的真千金", "雅加达战神赘婿（译制版）"},
				PreviewURL: "https://music.example.invalid/preview/os_m05", SourceName: "海外短剧热歌日更基线",
			},
			Curve: "new_burst", LaunchAgo: 5, BaseHeat: 684.2, Volatility: 0.11,
		},
		{
			Item: MusicItem{
				ID: "os_m06", Title: "Tokyo Velvet Shadow (日系悬疑弦乐)", Artist: "TikTok CML Japan", Market: MarketOverseas, Language: "纯音乐",
				SourcePlatform: "TikTok Creative Center", MoodCategory: MoodSuspenseTwist,
				PlotScenes: []string{"日韩财阀暗战", "秘密契约曝光", "豪宅心理博弈"},
				DropHookHint: "0:10 钢琴冷冽高音配低沉大提琴，精准匹配日韩本土短剧悬疑高潮",
				BPM: 98, DurationSec: 110, CommercialSafe: true,
				LinkedDramas: []string{"东京财阀的秘密契约妻", "首尔财阀小女儿的复仇法则"},
				PreviewURL: "https://music.example.invalid/preview/os_m06", SourceName: "海外短剧热歌日更基线",
			},
			Curve: "new_burst", LaunchAgo: 4, BaseHeat: 538.9, Volatility: 0.10,
		},
		{
			Item: MusicItem{
				ID: "os_m07", Title: "Lágrimas de Oro (拉美深情吉他)", Artist: "Mateo Solis", Market: MarketOverseas, Language: "西语",
				SourcePlatform: "Spotify Viral", MoodCategory: MoodEmotionalTear,
				PlotScenes: []string{"拉美豪门虐恋", "亲情决裂", "重逢拥抱"},
				DropHookHint: "0:15 弗拉门戈尼龙弦吉他转抒情副歌，西语/葡语译制剧转化利器",
				BPM: 76, DurationSec: 168, CommercialSafe: false,
				LinkedDramas: []string{"拉美豪门复仇玫瑰", "圣保罗亿万继承人与萌宝"},
				PreviewURL: "https://music.example.invalid/preview/os_m07", SourceName: "海外短剧热歌日更基线",
			},
			Curve: "rising", LaunchAgo: 13, BaseHeat: 496.4, Volatility: 0.09,
		},
		{
			Item: MusicItem{
				ID: "os_m08", Title: "Velvet Trap (CML Dark Tension)", Artist: "TikTok CML Studio", Market: MarketOverseas, Language: "纯音乐",
				SourcePlatform: "TikTok Creative Center", MoodCategory: MoodSuspenseTwist,
				PlotScenes: []string{"遗嘱争夺", "幕后黑手现身", "悬疑卡点断章"},
				DropHookHint: "0:14 剧烈低音冲击后留白1.5秒，适合每集末尾卡付费点悬念",
				BPM: 106, DurationSec: 94, CommercialSafe: true,
				LinkedDramas: []string{"伦敦庄园暗影：致命遗嘱", "黑手党教父的契约新娘"},
				PreviewURL: "https://music.example.invalid/preview/os_m08", SourceName: "海外短剧热歌日更基线",
			},
			Curve: "steady", LaunchAgo: 18, BaseHeat: 468.1, Volatility: 0.08,
		},
		{
			Item: MusicItem{
				ID: "os_m09", Title: "Golden Hour Tears (CML Emotional Strings)", Artist: "TikTok CML Studio", Market: MarketOverseas, Language: "纯音乐",
				SourcePlatform: "TikTok Creative Center", MoodCategory: MoodEmotionalTear,
				PlotScenes: []string{"年代逆袭落泪", "误会冰释", "温柔告白"},
				DropHookHint: "0:18 弦乐情绪爬升，商用免版权，适配欧美/东南亚情感投流素材",
				BPM: 74, DurationSec: 122, CommercialSafe: true,
				LinkedDramas: []string{"重返1995：矽谷女大亨（译制版）", "曼谷豪门真假千金（译制版）"},
				PreviewURL: "https://music.example.invalid/preview/os_m09", SourceName: "海外短剧热歌日更基线",
			},
			Curve: "rising", LaunchAgo: 10, BaseHeat: 482.6, Volatility: 0.08,
		},
		{
			Item: MusicItem{
				ID: "os_m10", Title: "Sugar Chaos (Funny Twist Pop)", Artist: "Mina & The Pops", Market: MarketOverseas, Language: "英语",
				SourcePlatform: "Apple Music Top", MoodCategory: MoodSweetComedy,
				PlotScenes: []string{"乌龙闪婚", "冤家互怼", "萌宝神操作"},
				DropHookHint: "0:04 弹跳合成器切入，适合轻松浪漫喜剧开场抓眼球",
				BPM: 122, DurationSec: 142, CommercialSafe: false,
				LinkedDramas: []string{"圣保罗亿万继承人与萌宝", "校园女王的秘密身份"},
				PreviewURL: "https://music.example.invalid/preview/os_m10", SourceName: "海外短剧热歌日更基线",
			},
			Curve: "steady", LaunchAgo: 20, BaseHeat: 454.3, Volatility: 0.08,
		},
	}
}

// generateBaselineSnapshots produces 30 days of realistic historical snapshots ending on anchorEndDate.
func generateBaselineSnapshots(anchorEndDate time.Time, days int) []DailySnapshot {
	if days <= 0 {
		days = 30
	}
	dSeeds := baselineDramaSeeds()
	mSeeds := baselineMusicSeeds()

	snapshots := make([]DailySnapshot, 0, days)
	var prevDramaRank map[string]int
	var prevDramaHeat map[string]float64
	var prevMusicRank map[string]int
	var prevMusicHeat map[string]float64

	for offset := days - 1; offset >= 0; offset-- {
		dayTime := anchorEndDate.AddDate(0, 0, -offset)
		dateStr := dayTime.Format("2006-01-02")
		dayIdx := days - 1 - offset // 0 .. days-1

		dramas := make([]DramaItem, 0, len(dSeeds))
		for _, seed := range dSeeds {
			// offset is days before anchorEndDate; if LaunchAgo < offset, title hasn't launched yet!
			if seed.LaunchAgo < offset {
				continue
			}
			item := seed.Item
			releaseTime := anchorEndDate.AddDate(0, 0, -seed.LaunchAgo)
			item.ReleaseDate = releaseTime.Format("2006-01-02")
			item.SnapshotDate = dateStr
			item.RunningDays = seed.LaunchAgo - offset + 1
			item.IsNew = item.RunningDays <= 7

			factor := curveFactor(seed.Curve, dayIdx, days, item.RunningDays, seed.Item.ID, seed.Volatility)
			item.HeatScore = round1(seed.BaseHeat * factor)
			item.ViewsDelta = int64(math.Round(float64(seed.BaseViews) * factor))
			if prevHeat, ok := prevDramaHeat[item.ID]; ok && prevHeat > 0 {
				item.GrowthPct = round1(((item.HeatScore - prevHeat) / prevHeat) * 100.0)
			} else {
				item.GrowthPct = initialGrowthForCurve(seed.Curve, seed.Item.ID)
			}
			// Boost rising/new_burst daily momentum cleanly
			if seed.Curve == "rising" && item.GrowthPct < 18 {
				item.GrowthPct = round1(22.0 + deterministicNoise(seed.Item.ID, dayIdx)*14.0)
			} else if seed.Curve == "new_burst" && item.GrowthPct < 28 {
				item.GrowthPct = round1(34.0 + deterministicNoise(seed.Item.ID, dayIdx)*22.0)
			}
			NormalizeDramaItem(&item)
			dramas = append(dramas, item)
		}

		// Sort dramas by HeatScore desc to assign daily Rank and RankDelta
		sort.SliceStable(dramas, func(i, j int) bool {
			if dramas[i].HeatScore != dramas[j].HeatScore {
				return dramas[i].HeatScore > dramas[j].HeatScore
			}
			return dramas[i].ID < dramas[j].ID
		})
		curDramaRank := make(map[string]int, len(dramas))
		curDramaHeat := make(map[string]float64, len(dramas))
		for idx := range dramas {
			dramas[idx].Rank = idx + 1
			if prevRank, ok := prevDramaRank[dramas[idx].ID]; ok {
				dramas[idx].RankDelta = prevRank - dramas[idx].Rank
			} else {
				dramas[idx].RankDelta = 0
			}
			dramas[idx].RankDeltaLabel = FormatRankDelta(dramas[idx].RankDelta, dramas[idx].IsNew)
			curDramaRank[dramas[idx].ID] = dramas[idx].Rank
			curDramaHeat[dramas[idx].ID] = dramas[idx].HeatScore
		}

		music := make([]MusicItem, 0, len(mSeeds))
		for _, seed := range mSeeds {
			if seed.LaunchAgo < offset {
				continue
			}
			item := seed.Item
			runningDays := seed.LaunchAgo - offset + 1
			item.IsNew = runningDays <= 7
			item.SnapshotDate = dateStr

			factor := curveFactor(seed.Curve, dayIdx, days, runningDays, seed.Item.ID, seed.Volatility)
			item.HeatScore = round1(seed.BaseHeat * factor)
			if prevHeat, ok := prevMusicHeat[item.ID]; ok && prevHeat > 0 {
				item.GrowthPct = round1(((item.HeatScore - prevHeat) / prevHeat) * 100.0)
			} else {
				item.GrowthPct = initialGrowthForCurve(seed.Curve, seed.Item.ID)
			}
			if seed.Curve == "rising" && item.GrowthPct < 15 {
				item.GrowthPct = round1(19.0 + deterministicNoise(seed.Item.ID, dayIdx)*12.0)
			} else if seed.Curve == "new_burst" && item.GrowthPct < 24 {
				item.GrowthPct = round1(30.0 + deterministicNoise(seed.Item.ID, dayIdx)*18.0)
			}
			NormalizeMusicItem(&item)
			music = append(music, item)
		}

		sort.SliceStable(music, func(i, j int) bool {
			if music[i].HeatScore != music[j].HeatScore {
				return music[i].HeatScore > music[j].HeatScore
			}
			return music[i].ID < music[j].ID
		})
		curMusicRank := make(map[string]int, len(music))
		curMusicHeat := make(map[string]float64, len(music))
		for idx := range music {
			music[idx].Rank = idx + 1
			if prevRank, ok := prevMusicRank[music[idx].ID]; ok {
				music[idx].RankDelta = prevRank - music[idx].Rank
			} else {
				music[idx].RankDelta = 0
			}
			music[idx].RankDeltaLabel = FormatRankDelta(music[idx].RankDelta, music[idx].IsNew)
			curMusicRank[music[idx].ID] = music[idx].Rank
			curMusicHeat[music[idx].ID] = music[idx].HeatScore
		}

		snapshots = append(snapshots, DailySnapshot{
			Date:        dateStr,
			GeneratedAt: dayTime.Format(time.RFC3339),
			Trigger:     "baseline",
			Dramas:      dramas,
			Music:       music,
		})

		prevDramaRank = curDramaRank
		prevDramaHeat = curDramaHeat
		prevMusicRank = curMusicRank
		prevMusicHeat = curMusicHeat
	}

	return snapshots
}

func curveFactor(curve string, dayIdx, totalDays, runningDays int, id string, vol float64) float64 {
	progress := float64(dayIdx) / float64(maxInt(totalDays-1, 1))
	wave := (deterministicNoise(id, dayIdx) - 0.5) * 2.0 * vol // -vol .. +vol
	var trend float64
	switch curve {
	case "evergreen":
		trend = 0.96 + 0.08*math.Sin(progress*math.Pi*2.0)
	case "rising":
		trend = 0.62 + 0.54*progress
	case "new_burst":
		ramp := math.Min(1.0, float64(runningDays)/5.0)
		trend = 0.72 + 0.44*ramp
	case "cooling":
		trend = 1.14 - 0.30*progress
	default: // steady
		trend = 0.94 + 0.10*progress
	}
	f := trend + wave
	if f < 0.35 {
		f = 0.35
	}
	return f
}

func initialGrowthForCurve(curve string, id string) float64 {
	n := deterministicNoise(id, 0)
	switch curve {
	case "new_burst":
		return round1(38.0 + n*28.0)
	case "rising":
		return round1(22.0 + n*16.0)
	case "cooling":
		return round1(-6.0 + n*4.0)
	default:
		return round1(4.0 + n*8.0)
	}
}

// deterministicNoise returns a repeatable pseudo-random float in [0, 1).
func deterministicNoise(key string, step int) float64 {
	var h uint64 = 14695981039346656037
	s := fmt.Sprintf("%s#%d", key, step)
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return float64(h%10000) / 10000.0
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
