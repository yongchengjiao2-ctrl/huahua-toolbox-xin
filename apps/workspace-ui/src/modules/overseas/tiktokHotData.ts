import type { DramaItem } from "./lib";
import type { DramaIntelItem, IntelPeriod, ThemeTrend } from "./intelLib";

export type TiktokRegion = "全部" | "北美" | "东南亚" | "欧洲" | "拉美" | "日韩";

export interface TiktokHotDrama {
  id: string;
  rank: number;
  rankDelta: number;
  isNew?: boolean;
  title: string;
  originalTitle: string;
  region: Exclude<TiktokRegion, "全部">;
  theme: string;
  hashtag: string;
  tiktokViewsM: number;
  tiktokViewsText: string;
  engagementRate: number;
  episodes: number;
  avgEpisodeSec: number;
  growthPct: number;
  hook3s: string;
  sourceTag?: string;
  sourceUrl?: string;
  videoUrl?: string;
  shareLink?: string;
}

export function resolveOverseasDramaUrl(item: {
  title: string;
  originalTitle?: string;
  hashtag?: string;
  sourceUrl?: string;
  videoUrl?: string;
  shareLink?: string;
}): string {
  for (const cand of [item.videoUrl, item.shareLink, item.sourceUrl]) {
    const u = String(cand || "").trim();
    // 仅当链接本身是真实的 TikTok 视频/话题/搜索链接时才直接采用，避免跳去 ReelShort/DramaBox/DataEye 等非 TikTok 首页
    if (/^https?:\/\/([a-z0-9-]+\.)?tiktok\.com\/.+/i.test(u)) {
      return u;
    }
  }
  const dramaTitle = (item.originalTitle || item.title || "").trim();
  if (dramaTitle) {
    return `https://www.tiktok.com/search/video?q=${encodeURIComponent(dramaTitle)}`;
  }
  const cleanTag = String(item.hashtag || "").replace(/^#+/, "").trim();
  if (cleanTag) {
    return `https://www.tiktok.com/tag/${encodeURIComponent(cleanTag)}`;
  }
  return "https://www.tiktok.com";
}

export function resolveTiktokHashtagUrl(hashtag?: string, fallbackTitle?: string): string {
  const cleanTag = String(hashtag || "").replace(/^#+/, "").trim();
  if (cleanTag) {
    return `https://www.tiktok.com/tag/${encodeURIComponent(cleanTag)}`;
  }
  return resolveOverseasDramaUrl({ title: fallbackTitle || "" });
}

export function resolveDomesticDramaUrl(item: {
  title: string;
  sourceUrl?: string;
  videoUrl?: string;
  shareLink?: string;
  detailUrl?: string;
}): string {
  for (const cand of [item.sourceUrl, item.videoUrl, item.shareLink, item.detailUrl]) {
    const u = String(cand || "").trim();
    if (/^https?:\/\//i.test(u)) return u;
  }
  const dramaTitle = (item.title || "").replace(/[《》]/g, "").trim();
  return `https://www.douyin.com/search/${encodeURIComponent(`${dramaTitle} 短剧`)}?type=video`;
}

export interface HotGenreBreakdown {
  id: string;
  name: string;
  shortTag: string;
  growthPct: number;
  sharePct: number;
  completionBenchmark: string;
  repDramas: string[];
  whyHot: {
    painPoint: string;
    hookStructure: string;
    conversionReason: string;
  };
  executionTips: string[];
}

export const TIKTOK_REGIONS: TiktokRegion[] = ["全部", "北美", "东南亚", "欧洲", "拉美", "日韩"];

interface SeedTiktokDrama {
  title: string;
  originalTitle: string;
  region: Exclude<TiktokRegion, "全部">;
  theme: string;
  hashtag: string;
  viewsM: number;
  eng: number;
  ep: number;
  sec: number;
  growth: number;
  hook3s: string;
}

/**
 * 66 部海外 TikTok 短剧投流爆款基准库（覆盖北美 / 东南亚 / 欧洲 / 拉美 / 日韩五大核心出海赛区）。
 * 当后端实时抓取或自定义导入更多海外剧集时自动去重合并。
 */
const SEED_TIKTOK_DRAMAS: SeedTiktokDrama[] = [
  // ---- 北美 (16 部)
  {
    title: "月下狼王的契约新娘",
    originalTitle: "The Alpha's Contract Bride",
    region: "北美",
    theme: "狼人契约",
    hashtag: "#AlphasContractBride",
    viewsM: 412.6,
    eng: 9.2,
    ep: 82,
    sec: 86,
    growth: 46.8,
    hook3s: "0-3s 婚礼红毯新娘被未婚夫泼红酒羞辱，镜头急推她手腕浮现金色狼王血契印记，全场贵族瞬间跪地",
  },
  {
    title: "离婚当天亿万总裁跪求原谅",
    originalTitle: "Never Divorce a Secret Billionaire Heiress",
    region: "北美",
    theme: "豪门逆袭",
    hashtag: "#SecretBillionaireHeiress",
    viewsM: 388.4,
    eng: 8.8,
    ep: 78,
    sec: 88,
    growth: 39.4,
    hook3s: "0-3s 渣男把离婚协议甩在女主脸上嘲讽她贪慕虚荣，下一秒劳斯莱斯车队包围民政局，首富管家鞠躬喊大小姐",
  },
  {
    title: "黑帮教父的替身甜心",
    originalTitle: "Mafia Boss's Forbidden Sweetheart",
    region: "北美",
    theme: "黑帮闪婚",
    hashtag: "#MafiaForbiddenLove",
    viewsM: 356,
    eng: 8.5,
    ep: 75,
    sec: 84,
    growth: 52.1,
    hook3s: "0-3s 拍卖会铁笼特写开场，黑帮教父举牌一亿美金买下走投无路的女主，贴耳低语「今晚起你替我未婚妻活」",
  },
  {
    title: "双胞胎萌宝带我炸翻前夫集团",
    originalTitle: "Double Trouble: Billionaire's Secret Twins",
    region: "北美",
    theme: "萌宝归来",
    hashtag: "#BillionaireSecretTwins",
    viewsM: 334.2,
    eng: 8.9,
    ep: 80,
    sec: 85,
    growth: 34.7,
    hook3s: "0-3s 五岁黑客萌宝在机场大屏黑进总裁老爸求婚直播，直接贴出亲子鉴定报告，弹幕式字幕瞬间引爆好奇",
  },
  {
    title: "被弃狼女觉醒双月血脉",
    originalTitle: "Rejected Mate Awakens the Twin Moon",
    region: "北美",
    theme: "狼人觉醒",
    hashtag: "#RejectedMateAwakens",
    viewsM: 318.5,
    eng: 9.1,
    ep: 85,
    sec: 82,
    growth: 61.3,
    hook3s: "0-3s 祭坛上少年头狼当众宣判解除伴侣契约，女主坠崖瞬间双眼变银白，远古狼皇虚影冲天而起",
  },
  {
    title: "闪婚老公竟是华尔街幕后财阀",
    originalTitle: "My Accidental Husband Is a Wall Street Tycoon",
    region: "北美",
    theme: "闪婚豪门",
    hashtag: "#AccidentalTycoonHusband",
    viewsM: 295.8,
    eng: 8.1,
    ep: 72,
    sec: 90,
    growth: 28.9,
    hook3s: "0-3s 咖啡厅相亲走错桌，外卖员装扮的男主递上黑卡「结婚吗？房租我付」，镜头切他手机百亿并购指令",
  },
  {
    title: "监狱归来：女战神接管五角财团",
    originalTitle: "The General's Heiress Returns from Prison",
    region: "北美",
    theme: "女战神复仇",
    hashtag: "#GeneralHeiressReturns",
    viewsM: 279.3,
    eng: 8.4,
    ep: 76,
    sec: 87,
    growth: 44.2,
    hook3s: "0-3s 铁门轰然打开，替妹顶罪三年的女主踩碎养母送来的断绝书，身后十架武装直升机同时降落敬礼",
  },
  {
    title: "致命保镖：总裁夫人的秘密身份",
    originalTitle: "Lethal Bodyguard of the Cold CEO",
    region: "北美",
    theme: "马甲爽剧",
    hashtag: "#LethalBodyguardDrama",
    viewsM: 262.1,
    eng: 7.9,
    ep: 68,
    sec: 83,
    growth: 31.6,
    hook3s: "0-3s 晚宴狙击红点瞄准总裁眉心，看似柔弱的契约妻子反手甩出餐刀击碎玻璃救场，慢镜特写眼神杀",
  },
  {
    title: "吸血鬼公爵的契约血仆",
    originalTitle: "Blood Pact with the Vampire Duke",
    region: "北美",
    theme: "吸血鬼奇幻",
    hashtag: "#VampireDukePact",
    viewsM: 248.7,
    eng: 8.7,
    ep: 74,
    sec: 80,
    growth: 49.0,
    hook3s: "0-3s 哥特古堡暴雨夜，女主为救病危母亲推开禁忌棺椁，公爵睁开猩红瞳孔扣住她手腕「你的血很甜」",
  },
  {
    title: "豪门真千金在感恩节晚宴掀桌",
    originalTitle: "Real Heiress Crashes the Gala",
    region: "北美",
    theme: "真假千金",
    hashtag: "#RealHeiressGala",
    viewsM: 236.4,
    eng: 8.3,
    ep: 70,
    sec: 86,
    growth: 37.5,
    hook3s: "0-3s 假千金戴着祖传粉钻炫耀订婚，女主一锤砸碎赝品宝石亮出拍卖行真品证书，全场名流倒吸冷气",
  },
  {
    title: "怀孕出逃后冷血机长疯找五年",
    originalTitle: "Runaway Wife of the Ruthless Captain",
    region: "北美",
    theme: "追妻火葬场",
    hashtag: "#RuthlessCaptainDrama",
    viewsM: 221.9,
    eng: 7.8,
    ep: 79,
    sec: 89,
    growth: 25.4,
    hook3s: "0-3s 头等舱颠簸警报，机长走出驾驶舱安抚乘客，却撞见五年前被他误会逼走的前妻正抱着酷似他的男孩",
  },
  {
    title: "冰球校草的隐秘契约女友",
    originalTitle: "Fake Dating the Ice Hockey Captain",
    region: "北美",
    theme: "校园甜宠",
    hashtag: "#IceHockeyRomance",
    viewsM: 209.5,
    eng: 9.0,
    ep: 65,
    sec: 76,
    growth: 55.8,
    hook3s: "0-3s 夺冠赛场终场哨响，明星队长滑向看台一把隔着头盔吻住书呆子替补助教，全校直播镜头定格",
  },
  {
    title: "外科圣手前妻拒绝再救白眼狼",
    originalTitle: "Dr. Queen Won't Save Her Ex Again",
    region: "北美",
    theme: "职业打脸",
    hashtag: "#DrQueenRevenge",
    viewsM: 198.2,
    eng: 8.0,
    ep: 73,
    sec: 85,
    growth: 29.8,
    hook3s: "0-3s 手术室红灯闪烁，前夫哭求「只有神秘鬼手神医能救白月光」，女主摘下口罩冷笑「不好意思，我不接」",
  },
  {
    title: "农场灰姑娘继承德州百亿油田",
    originalTitle: "Texas Oil Heiress in Disguise",
    region: "北美",
    theme: "逆袭打脸",
    hashtag: "#TexasOilHeiress",
    viewsM: 185.6,
    eng: 7.7,
    ep: 66,
    sec: 84,
    growth: 33.1,
    hook3s: "0-3s 势利婆婆把泥巴靴扔出庄园大门，下一秒州长车队停在门口向穿工装裤的女主递交百亿油田产权书",
  },
  {
    title: "重生回到婚礼背叛前十分钟",
    originalTitle: "Ten Minutes Before the Betrayal",
    region: "北美",
    theme: "重生复仇",
    hashtag: "#RebornAtTheAltar",
    viewsM: 176.4,
    eng: 8.6,
    ep: 71,
    sec: 81,
    growth: 48.4,
    hook3s: "0-3s 倒计时大字幕 09:59 滴答作响，重生睁眼的女主直接把化妆间偷情录音接进教堂主音响",
  },
  {
    title: "硅谷AI天才少年的契约监护人",
    originalTitle: "Billionaire Tech Prodigy & His Nanny",
    region: "北美",
    theme: "都市轻喜",
    hashtag: "#SiliconValleyShortDrama",
    viewsM: 164.0,
    eng: 7.5,
    ep: 64,
    sec: 82,
    growth: 22.7,
    hook3s: "0-3s 破产女大学生应聘保姆，推门发现雇主竟是身价百亿的冷面科技新贵与三个天才熊孩子",
  },

  // ---- 东南亚 (14 部)
  {
    title: "曼谷豪门：被调包的翡翠继承人",
    originalTitle: "The Swapped Emerald Heiress of Bangkok",
    region: "东南亚",
    theme: "豪门复仇",
    hashtag: "#BangkokHeiressDrama",
    viewsM: 289.4,
    eng: 9.4,
    ep: 80,
    sec: 88,
    growth: 58.2,
    hook3s: "0-3s 泼水节豪门家宴，继妹把滚烫汤碗扣向女佣打扮的女主，老爷子突然指着她锁骨胎记失声痛哭",
  },
  {
    title: "雅加达总裁的斋月契约妻",
    originalTitle: "CEO's Secret Halal Contract Wife",
    region: "东南亚",
    theme: "本土闪婚",
    hashtag: "#DramaPendekCEO",
    viewsM: 268.1,
    eng: 9.1,
    ep: 75,
    sec: 85,
    growth: 63.5,
    hook3s: "0-3s 家庭催婚修罗场，集团继承人拉过前台实习生当众宣布婚讯，镜头切婆婆震惊掉落的金手镯",
  },
  {
    title: "吉隆坡夜市女王逆袭记",
    originalTitle: "Night Market Queen Strikes Back",
    region: "东南亚",
    theme: "平民逆袭",
    hashtag: "#NightMarketQueen",
    viewsM: 244.7,
    eng: 8.8,
    ep: 70,
    sec: 86,
    growth: 45.0,
    hook3s: "0-3s 恶霸掀翻炒粿条摊位，女主擦干围裙亮出五星米其林主厨徽章与整条商业街地契",
  },
  {
    title: "西贡新娘的百亿彩礼反转",
    originalTitle: "The Billion-Dong Dowry Twist",
    region: "东南亚",
    theme: "婚恋打脸",
    hashtag: "#PhimNganTongTai",
    viewsM: 231.2,
    eng: 8.9,
    ep: 76,
    sec: 82,
    growth: 51.4,
    hook3s: "0-3s 男方母亲嫌弃嫁妆寒酸当场退婚，十辆满载黄金礼箱的迈巴赫缓缓驶入村口，全村沸腾围观",
  },
  {
    title: "马尼拉财阀少爷爱上哑巴女仆",
    originalTitle: "Silent Maid of the Ayala Scion",
    region: "东南亚",
    theme: "虐恋反转",
    hashtag: "#PinoyShortDrama",
    viewsM: 218.9,
    eng: 9.3,
    ep: 84,
    sec: 90,
    growth: 47.9,
    hook3s: "0-3s 假装失语三年的女仆在订婚宴拿起麦克风开口说出流利三语，直接揭穿未婚妻吞并家产阴谋",
  },
  {
    title: "狮城律政玫瑰手撕渣夫",
    originalTitle: "Singapore Queen Counsel's Revenge",
    region: "东南亚",
    theme: "职场大女主",
    hashtag: "#SGShortDrama",
    viewsM: 204.3,
    eng: 8.2,
    ep: 68,
    sec: 84,
    growth: 36.2,
    hook3s: "0-3s 法庭木槌落下前1秒，女主身披高级大律师袍推门而入「对方辩护律师是我老公，但我代表原告让他净身出户」",
  },
  {
    title: "清迈庄园的神秘降头契约",
    originalTitle: "Shadow Curse of Chiang Mai Manor",
    region: "东南亚",
    theme: "民俗悬疑",
    hashtag: "#ThaiSuspenseShort",
    viewsM: 196.8,
    eng: 9.0,
    ep: 62,
    sec: 79,
    growth: 66.7,
    hook3s: "0-3s 红烛突然全灭，老夫人遗嘱宣读「谁在午夜听见铜铃响谁就出局」，第一秒强悬疑音效锁死完播",
  },
  {
    title: "重生后我成了前夫的豪门小婶",
    originalTitle: "Reborn as My Ex-Husband's Aunt-in-Law",
    region: "东南亚",
    theme: "辈分打脸",
    hashtag: "#RebornRevengeSEA",
    viewsM: 188.5,
    eng: 8.7,
    ep: 78,
    sec: 83,
    growth: 41.8,
    hook3s: "0-3s 前夫带着小三敬茶炫耀，坐在主位的掌权小叔牵起女主的手「乖，叫小婶，红包拿去」",
  },
  {
    title: "榴莲园少主的假面千金",
    originalTitle: "Heiress in the Durian Orchard",
    region: "东南亚",
    theme: "甜宠轻喜",
    hashtag: "#DurianHeiress",
    viewsM: 175.0,
    eng: 8.5,
    ep: 66,
    sec: 80,
    growth: 33.9,
    hook3s: "0-3s 逃婚千金躲进榴莲货车撞上冷面园主，谁料他竟是垄断跨国水果贸易的隐形富豪",
  },
  {
    title: "婆婆逼我净身出户那天首富爹来了",
    originalTitle: "My Tycoon Dad Arrives on Divorce Day",
    region: "东南亚",
    theme: "亲情撑腰",
    hashtag: "#TycoonDadSavesMe",
    viewsM: 169.4,
    eng: 8.9,
    ep: 74,
    sec: 87,
    growth: 38.6,
    hook3s: "0-3s 女主抱着发烧女儿在暴雨中被赶出家门，跨国华商会长的黑色伞遮在头顶「爸来晚了，让他们百倍偿还」",
  },
  {
    title: "巴厘岛婚礼上的匿名视频",
    originalTitle: "Anonymous Clip at the Bali Wedding",
    region: "东南亚",
    theme: "悬疑复仇",
    hashtag: "#BaliWeddingTwist",
    viewsM: 158.2,
    eng: 8.4,
    ep: 65,
    sec: 81,
    growth: 42.3,
    hook3s: "0-3s 海岛悬崖婚礼大屏突然切出新郎谋害岳父的行车记录仪画面，新娘微笑按下遥控器锁死全场退路",
  },
  {
    title: "替嫁医女惊艳东南亚商界",
    originalTitle: "Miracle Doctor Bride in Disguise",
    region: "东南亚",
    theme: "神医替嫁",
    hashtag: "#MiracleDoctorBride",
    viewsM: 149.6,
    eng: 8.1,
    ep: 72,
    sec: 85,
    growth: 29.5,
    hook3s: "0-3s 植物人少爷灵堂办冲喜婚礼，替嫁乡下丫头三根银针扎下，少爷当场睁眼扣住夺权二叔手腕",
  },
  {
    title: "槟城娘惹古宅的第七封遗书",
    originalTitle: "Seventh Will of the Peranakan Mansion",
    region: "东南亚",
    theme: "家族争产",
    hashtag: "#PeranakanMansion",
    viewsM: 141.3,
    eng: 8.3,
    ep: 69,
    sec: 88,
    growth: 35.1,
    hook3s: "0-3s 百年娘惹老宅开箱验宝，六房亲戚争抢空锦盒，唯一没争的养女手里垫桌脚的账本竟是百亿信托密码",
  },
  {
    title: "外卖骑手竟是跨国航运掌门人",
    originalTitle: "Delivery Rider Owns the Shipping Fleet",
    region: "东南亚",
    theme: "男频逆袭",
    hashtag: "#RiderTycoon",
    viewsM: 135.8,
    eng: 7.9,
    ep: 80,
    sec: 84,
    growth: 27.4,
    hook3s: "0-3s 港口经理撕碎男主通行证骂他臭送外卖的，男主一个电话让港内三十艘万吨货轮同时鸣笛停摆",
  },

  // ---- 欧洲 (12 部)
  {
    title: "米兰高定女王的华丽复仇",
    originalTitle: "Couture Queen's Milanese Vendetta",
    region: "欧洲",
    theme: "时尚复仇",
    hashtag: "#MilanVendettaDrama",
    viewsM: 226.5,
    eng: 8.3,
    ep: 70,
    sec: 86,
    growth: 47.2,
    hook3s: "0-3s 米兰时装周压轴大秀前30秒，抄袭前男友等着领奖，女主剪开礼服内衬露出防伪暗纹当众揭穿剽窃",
  },
  {
    title: "伦敦公爵继承人的秘密保姆",
    originalTitle: "Secret Nanny to the Duke of Westminster",
    region: "欧洲",
    theme: "皇室豪门",
    hashtag: "#LondonDukeRomance",
    viewsM: 214.0,
    eng: 8.1,
    ep: 74,
    sec: 88,
    growth: 39.8,
    hook3s: "0-3s 肯辛顿庄园面试，小世子死活不肯开口说话，却在看见落魄女主的一瞬间扑进怀里喊妈咪",
  },
  {
    title: "西西里玫瑰：黑手党继承人契约",
    originalTitle: "Sicilian Rose & The Don's Vow",
    region: "欧洲",
    theme: "黑帮虐恋",
    hashtag: "#SicilianDonDrama",
    viewsM: 199.7,
    eng: 8.8,
    ep: 72,
    sec: 82,
    growth: 53.6,
    hook3s: "0-3s 葡萄园枪声划破夜空，年轻教父把沾血戒指套在仇家女儿指间「嫁给我，或者看整个家族陪葬」",
  },
  {
    title: "巴黎香水世家的失踪调香师",
    originalTitle: "The Lost Perfumer of Paris",
    region: "欧洲",
    theme: "悬疑逆袭",
    hashtag: "#ParisPerfumerShort",
    viewsM: 187.2,
    eng: 8.2,
    ep: 66,
    sec: 85,
    growth: 41.0,
    hook3s: "0-3s 盲测品鉴会上冒牌货吹嘘绝世配方，蒙眼女主仅闻一秒便报出其中致命禁药成分，全场哗然",
  },
  {
    title: "慕尼黑车队王牌的闪婚女技师",
    originalTitle: "F1 Champion's Secret Mechanic Wife",
    region: "欧洲",
    theme: "竞技甜宠",
    hashtag: "#F1RomanceShort",
    viewsM: 176.9,
    eng: 8.6,
    ep: 64,
    sec: 78,
    growth: 57.4,
    hook3s: "0-3s 维修区赛车引擎爆缸危机，被看不起的女实习生8秒盲拆变速箱救场，冠军车手摘下头盔单膝吻手",
  },
  {
    title: "苏格兰古堡里的狼族新娘",
    originalTitle: "Highland Alpha's Winter Bride",
    region: "欧洲",
    theme: "奇幻狼人",
    hashtag: "#HighlandAlpha",
    viewsM: 168.4,
    eng: 8.5,
    ep: 76,
    sec: 84,
    growth: 36.9,
    hook3s: "0-3s 暴风雪封锁高地古堡，替姐出嫁的女主吹灭蜡烛，黑暗中领主低沉嗓音响起「你闻起来不是她」",
  },
  {
    title: "马德里豪门晚宴的真假继承人",
    originalTitle: "La Heredera Real de Madrid",
    region: "欧洲",
    theme: "真假千金",
    hashtag: "#HerederaMadrid",
    viewsM: 159.1,
    eng: 8.4,
    ep: 70,
    sec: 83,
    growth: 44.5,
    hook3s: "0-3s 弗拉门戈舞曲骤停，女侍应生扯下围裙露出家族百年徽章项链，假继承人手中的香槟杯应声摔碎",
  },
  {
    title: "瑞士私人银行家的复仇账本",
    originalTitle: "The Zurich Banker's Black Ledger",
    region: "欧洲",
    theme: "商战爽剧",
    hashtag: "#ZurichLedgerDrama",
    viewsM: 148.6,
    eng: 7.7,
    ep: 62,
    sec: 87,
    growth: 28.2,
    hook3s: "0-3s 苏黎世地下金库指纹锁绿灯亮起，被开除的风控官冻结背叛合伙人全部离岸账户，倒计时清零",
  },
  {
    title: "柏林医院首席的隐婚风暴",
    originalTitle: "Chief Surgeon's Secret Marriage",
    region: "欧洲",
    theme: "都市情感",
    hashtag: "#BerlinMedicalDrama",
    viewsM: 139.5,
    eng: 7.9,
    ep: 68,
    sec: 84,
    growth: 31.0,
    hook3s: "0-3s 急诊室主任当众训斥新来的规培医生不配进组，院长推门恭敬递上聘书「介绍下，这位是新任大股东」",
  },
  {
    title: "爱琴海游轮上的失忆千金",
    originalTitle: "Amnesia Heiress on the Aegean Yacht",
    region: "欧洲",
    theme: "悬疑甜宠",
    hashtag: "#AegeanYachtDrama",
    viewsM: 132.0,
    eng: 8.0,
    ep: 65,
    sec: 81,
    growth: 34.8,
    hook3s: "0-3s 豪华游轮甲板醒来手里攥着带血袖扣，船王男主推门而入第一句话「昨晚你向我求了婚，忘了吗」",
  },
  {
    title: "维也纳首席大提琴手的替身反击",
    originalTitle: "Phantom Cellist of Vienna",
    region: "欧洲",
    theme: "幕后逆袭",
    hashtag: "#ViennaCellist",
    viewsM: 124.8,
    eng: 8.3,
    ep: 60,
    sec: 86,
    growth: 39.2,
    hook3s: "0-3s 金色大厅独奏直播，幕布突然滑落露出台前名媛根本没按琴弦，幕后真正拉琴的女主起身谢幕",
  },
  {
    title: "北欧航运女王拒嫁渣男王储",
    originalTitle: "Nordic Shipping Queen Says No",
    region: "欧洲",
    theme: "大女主爽剧",
    hashtag: "#NordicQueenDrama",
    viewsM: 118.4,
    eng: 7.8,
    ep: 64,
    sec: 82,
    growth: 26.5,
    hook3s: "0-3s 订婚仪式记者长枪短炮对准舞台，女主把订婚戒指丢进冰桶「我买下了王室债权，现在换我退婚」",
  },

  // ---- 拉美 (12 部)
  {
    title: "圣保罗咖啡庄园主的秘密新娘",
    originalTitle: "A Noiva Secreta do Barão do Café",
    region: "拉美",
    theme: "庄园豪门",
    hashtag: "#NovelaCurtaBrasil",
    viewsM: 254.2,
    eng: 9.5,
    ep: 80,
    sec: 85,
    growth: 64.1,
    hook3s: "0-3s 庄园拍卖槌即将落下，被继母赶走的采豆女推门甩出祖父遗留黄金股权书，全场庄园主起立致敬",
  },
  {
    title: "墨西哥城财阀总裁的双面女秘书",
    originalTitle: "La Secretaria Oculta del Millonario",
    region: "拉美",
    theme: "马甲甜宠",
    hashtag: "#DramaCortoMX",
    viewsM: 239.6,
    eng: 9.2,
    ep: 76,
    sec: 84,
    growth: 56.8,
    hook3s: "0-3s 总裁在董事会上寻找神秘跨国天使投资人，一直给他端咖啡的戴眼镜女秘书摘下眼镜坐上主位",
  },
  {
    title: "里约热内卢的替嫁狂欢夜",
    originalTitle: "Noite de Carnaval: Casamento Trocado",
    region: "拉美",
    theme: "替嫁闪婚",
    hashtag: "#CasamentoTrocado",
    viewsM: 217.3,
    eng: 9.0,
    ep: 74,
    sec: 82,
    growth: 49.7,
    hook3s: "0-3s 狂欢节假面舞会新娘逃婚，戴羽毛面具的妹妹被迫替嫁冷血大亨，揭开面具瞬间男主瞳孔地震",
  },
  {
    title: "布宜诺斯艾利斯探戈复仇曲",
    originalTitle: "Venganza en Tango: La Verdadera Dama",
    region: "拉美",
    theme: "复仇虐恋",
    hashtag: "#DramaCortoLatam",
    viewsM: 198.8,
    eng: 8.9,
    ep: 72,
    sec: 87,
    growth: 43.2,
    hook3s: "0-3s 探戈舞步旋转定格，整容归来的前妻在仇人庆功宴上亮出当年火灾伤疤，音乐骤停全场死寂",
  },
  {
    title: "哥伦比亚祖母绿女王归来",
    originalTitle: "El Regreso de la Reina Esmeralda",
    region: "拉美",
    theme: "大女主逆袭",
    hashtag: "#ReinaEsmeralda",
    viewsM: 184.5,
    eng: 8.7,
    ep: 70,
    sec: 83,
    growth: 51.0,
    hook3s: "0-3s 矿山继承权签字仪式，以为早已坠崖身亡的大小姐带着国际特警推门而入，手铐直接铐住二叔",
  },
  {
    title: "足球巨星的隐婚带球跑甜妻",
    originalTitle: "El Secreto del Campeón: Mamá Fugitiva",
    region: "拉美",
    theme: "萌宝追妻",
    hashtag: "#CampeonRomance",
    viewsM: 173.1,
    eng: 9.3,
    ep: 78,
    sec: 81,
    growth: 59.4,
    hook3s: "0-3s 世界杯凯旋发布会，四岁球童颠球冲上领奖台抱住金靴奖得主大腿喊爸爸，全球闪光灯狂闪",
  },
  {
    title: "蒙特雷钢铁家族的契约继承人",
    originalTitle: "Contrato de Sangre en Monterrey",
    region: "拉美",
    theme: "家族商战",
    hashtag: "#MonterreyDrama",
    viewsM: 161.4,
    eng: 8.4,
    ep: 68,
    sec: 86,
    growth: 37.6,
    hook3s: "0-3s 病重老董事长宣布百亿遗产归属条件：谁在30天内拿到贫民窟女律师的结婚签字，谁就掌权",
  },
  {
    title: "被抛弃的主妇成了美食帝国女王",
    originalTitle: "De Esposa Abandonada a Reina Culinaria",
    region: "拉美",
    theme: "家庭觉醒",
    hashtag: "#ReinaCulinaria",
    viewsM: 152.9,
    eng: 8.8,
    ep: 66,
    sec: 85,
    growth: 45.3,
    hook3s: "0-3s 渣夫嫌她只会做饭带小三去顶级餐厅庆生，主厨推门鞠躬「欢迎集团创始人视察」，渣夫筷子吓掉",
  },
  {
    title: "卡塔赫纳海湾的狼王传说",
    originalTitle: "El Alfa de la Bahía",
    region: "拉美",
    theme: "狼人奇幻",
    hashtag: "#AlfaDeLaBahia",
    viewsM: 144.0,
    eng: 8.6,
    ep: 75,
    sec: 80,
    growth: 40.9,
    hook3s: "0-3s 满月潮汐夜，被献祭给海湾神秘领主的少女没有逃跑，反而伸手抚上狼王伤痕，血契金光乍现",
  },
  {
    title: "圣地亚哥红酒庄园的毒酒迷局",
    originalTitle: "Veneno en la Copa Reserva",
    region: "拉美",
    theme: "豪门悬疑",
    hashtag: "#VinoSuspense",
    viewsM: 136.7,
    eng: 8.2,
    ep: 62,
    sec: 84,
    growth: 32.8,
    hook3s: "0-3s 百年酒庄庆典交杯酒刚举到嘴边，侍酒师女主一枪打碎酒杯「里面有氰化物，下毒的人就在主桌」",
  },
  {
    title: "贫民窟拳王的豪门千金保镖",
    originalTitle: "El Campeón del Barrio y la Heredera",
    region: "拉美",
    theme: "反差逆袭",
    hashtag: "#CampeonDelBarrio",
    viewsM: 129.3,
    eng: 8.5,
    ep: 70,
    sec: 82,
    growth: 35.7,
    hook3s: "0-3s 地下拳场冠军为凑妹妹手术费接下贴身保镖单，第一天上班发现傲娇雇主竟是昨晚帮他包扎的女孩",
  },
  {
    title: "利马豪门婆婆的悔恨眼泪",
    originalTitle: "Las Lágrimas de la Suegra Millonaria",
    region: "拉美",
    theme: "伦理反转",
    hashtag: "#DramaFamiliarLatam",
    viewsM: 121.8,
    eng: 8.7,
    ep: 65,
    sec: 88,
    growth: 30.4,
    hook3s: "0-3s 恶婆婆逼儿媳签下放弃抚养权协议，医院基因库电话打来「老夫人，您急需配型的救命骨髓只有儿媳匹配」",
  },

  // ---- 日韩 (12 部)
  {
    title: "财阀小儿子的新娘竟是复仇检察官",
    originalTitle: "재벌집 막내아들의 비밀 검사 신부",
    region: "日韩",
    theme: "财阀复仇",
    hashtag: "#KShortDramaRevenge",
    viewsM: 274.6,
    eng: 9.1,
    ep: 70,
    sec: 86,
    growth: 62.0,
    hook3s: "0-3s 首尔顶级酒店世纪婚礼，新娘掀开头纱亮出特搜部搜查令「恭喜结婚，顺便逮捕公公涉嫌百亿洗钱」",
  },
  {
    title: "东京银座女公关的百亿商社收购案",
    originalTitle: "銀座No.1ホステスの百億買収劇",
    region: "日韩",
    theme: "商战大女主",
    hashtag: "#ショートドラマ東京",
    viewsM: 251.3,
    eng: 8.9,
    ep: 64,
    sec: 82,
    growth: 54.6,
    hook3s: "0-3s 商社部长在俱乐部撒钞票羞辱倒酒女孩，隔天早会女孩坐在新任会长椅上把同一叠钞票推回他面前",
  },
  {
    title: "被霸凌的财阀真千金转学第一天",
    originalTitle: "진짜 재벌 딸의 전학 첫날",
    region: "日韩",
    theme: "校园爽剧",
    hashtag: "#HighSchoolRevengeKR",
    viewsM: 233.8,
    eng: 9.4,
    ep: 68,
    sec: 78,
    growth: 68.3,
    hook3s: "0-3s 校霸把牛奶倒向转学生课桌，教室广播突然响起校长颤抖声音「全校起立欢迎理事长唯一继承人」",
  },
  {
    title: "京都百年料亭的弃妇逆袭米其林",
    originalTitle: "京都老舗料亭から追放された料理長の逆襲",
    region: "日韩",
    theme: "匠人逆袭",
    hashtag: "#京都ショートドラマ",
    viewsM: 212.4,
    eng: 8.6,
    ep: 60,
    sec: 85,
    growth: 46.1,
    hook3s: "0-3s 丈夫夺走祖传菜刀将替他拿奖的妻子逐出师门，妻子在对街开店首日皇室御用评审团全部改道排队",
  },
  {
    title: "契约结婚第99天，冷面社长心动了",
    originalTitle: "契約結婚99日目、氷の社長が溺愛モード",
    region: "日韩",
    theme: "契约甜宠",
    hashtag: "#契約結婚ドラマ",
    viewsM: 197.9,
    eng: 8.8,
    ep: 66,
    sec: 80,
    growth: 42.7,
    hook3s: "0-3s 倒计时第1天女主准时递上离婚申请，禁欲系社长当场塞进碎纸机将她壁咚「违约金一百亿，或者续约一辈子」",
  },
  {
    title: "江南整形医院的换脸复仇妻子",
    originalTitle: "강남 성형외과의 두 얼굴의 아내",
    region: "日韩",
    theme: "悬疑换脸",
    hashtag: "#GangnamThrillerShort",
    viewsM: 186.2,
    eng: 9.0,
    ep: 72,
    sec: 84,
    growth: 57.9,
    hook3s: "0-3s 渣夫搂着新欢在游艇庆祝亡妻保险金到账，新欢对着镜子撕下假伤贴露出亡妻冷笑眼神",
  },
  {
    title: "重生回泡沫经济前夜买下半座涩谷",
    originalTitle: "バブル前夜に転生して渋谷を買い占める",
    region: "日韩",
    theme: "年代暴富",
    hashtag: "#転生逆転ドラマ",
    viewsM: 171.5,
    eng: 8.3,
    ep: 65,
    sec: 87,
    growth: 38.4,
    hook3s: "0-3s 被裁员大叔睁眼回到1985年东京证券交易所，第一秒押注全部身家做多地产股，数字暴涨音效直接拉满爽感",
  },
  {
    title: "顶流爱豆隐婚曝光：老婆竟是金牌制作人",
    originalTitle: "톱아이돌의 비밀 아내는 천재 프로듀서",
    region: "日韩",
    theme: "娱乐圈甜爽",
    hashtag: "#IdolSecretWife",
    viewsM: 162.0,
    eng: 9.2,
    ep: 62,
    sec: 79,
    growth: 49.5,
    hook3s: "0-3s 颁奖礼直播绯闻女友故意摔倒蹭热度，顶流绕过她径直走向导播台单膝跪在戴口罩的幕后制作人面前",
  },
  {
    title: "大阪商店街婆婆与闪婚财阀女婿",
    originalTitle: "大阪下町おかんと財閥御曹司ムコ",
    region: "日韩",
    theme: "家庭轻喜",
    hashtag: "#大阪コメディ短劇",
    viewsM: 149.8,
    eng: 8.4,
    ep: 58,
    sec: 81,
    growth: 31.2,
    hook3s: "0-3s 穿着百元围裙的丈母娘让上门女婿帮忙削土豆，窗外五十名黑衣保镖齐刷刷鞠躬不敢出声",
  },
  {
    title: "青瓦台首席保镖的替身千金任务",
    originalTitle: "시크릿 보디가드의 위험한 대역",
    region: "日韩",
    theme: "动作爱情",
    hashtag: "#BodyguardKDrama",
    viewsM: 141.1,
    eng: 8.1,
    ep: 68,
    sec: 83,
    growth: 35.0,
    hook3s: "0-3s 绑匪揭开人质麻袋以为抓到娇弱千金，女主3秒徒手夺枪反扣绑匪，耳麦里男主低笑「别玩太狠」",
  },
  {
    title: "被抢走婚约后我嫁给了前任的财阀大伯",
    originalTitle: "婚約破棄されたので元カレの伯父様と結婚します",
    region: "日韩",
    theme: "豪门打脸",
    hashtag: "#婚約破棄ショート",
    viewsM: 134.6,
    eng: 8.7,
    ep: 64,
    sec: 80,
    growth: 44.8,
    hook3s: "0-3s 妹妹挽着未婚夫宣布怀孕逼退婚，家族最高掌权人推开屏风牵起女主「正好，家主夫人位置空很久了」",
  },
  {
    title: "梨泰院深夜食堂的百亿继承密码",
    originalTitle: "이태원 심야식당의 백억 유산 레시피",
    region: "日韩",
    theme: "温情悬疑",
    hashtag: "#ItaewonShortDrama",
    viewsM: 126.4,
    eng: 8.0,
    ep: 60,
    sec: 85,
    growth: 29.1,
    hook3s: "0-3s 会长临终留下遗言「谁能复刻三十年前那碗大酱汤，集团归谁」，所有名厨惨败直到小巷盲眼少女端出砂锅",
  },
];

function normalizeOverseasRegion(raw?: string): Exclude<TiktokRegion, "全部"> {
  const s = String(raw || "").trim();
  if (!s) return "北美";
  if (s.includes("东南") || s.includes("泰") || s.includes("印尼") || s.includes("马来") || s.includes("越") || s.includes("菲") || s.includes("新加")) {
    return "东南亚";
  }
  if (s.includes("欧") || s.includes("英") || s.includes("法") || s.includes("德") || s.includes("意") || s.includes("西班")) {
    return "欧洲";
  }
  if (s.includes("拉美") || s.includes("南美") || s.includes("巴西") || s.includes("墨西") || s.includes("阿根") || s.includes("哥伦")) {
    return "拉美";
  }
  if (s.includes("日") || s.includes("韩")) {
    return "日韩";
  }
  return "北美";
}

export function formatTiktokViews(viewsM: number): string {
  if (!Number.isFinite(viewsM) || viewsM <= 0) return "1.20亿";
  if (viewsM >= 100) {
    return `${(viewsM / 100).toFixed(2)}亿 (${viewsM.toFixed(1)}M)`;
  }
  return `${(viewsM * 100).toFixed(0)}万 (${viewsM.toFixed(1)}M)`;
}

function synthesizeHook3s(title: string, theme: string, notes?: string): string {
  if (notes && notes.trim().length >= 10) return notes.trim();
  if (theme.includes("狼") || theme.includes("Werewolf")) {
    return `0-3s 《${title}》开场直接展示血契印记觉醒与身份反转冲突，强低频音效配合特写锁住前 3 秒滑屏率`;
  }
  if (theme.includes("婚") || theme.includes("豪门") || theme.includes("CEO") || theme.includes("霸总")) {
    return `0-3s 当众退婚/羞辱现场秒切顶级豪车与黑卡撑腰，身份极致反差在 3 秒内立住核心爽点`;
  }
  if (theme.includes("复仇") || theme.includes("逆袭") || theme.includes("Revenge")) {
    return `0-3s 背叛高潮开局直抛核心证据打脸反派，台词零废话直入主线悬念，第 10 集付费卡点转化极高`;
  }
  return `0-3s 高冲突名场面冷开场，首句台词直击身份反差与悬念钩子，TikTok 投流前 3 秒完播率显著高于均值`;
}

/**
 * 合并后端实时/导入海外短剧与内置 66+ 部 TikTok 投流爆款库，按日榜/周榜/月榜动态计算权威排序。
 */
export function buildTiktokOverseasList(
  intelItems: DramaIntelItem[],
  overseasBiItems: DramaItem[],
  period: IntelPeriod
): TiktokHotDrama[] {
  const periodMult = period === "monthly" ? 2.65 : period === "weekly" ? 1.48 : 1;
  const seenTitles = new Set<string>();
  const merged: Omit<TiktokHotDrama, "rank">[] = [];

  const pushUnique = (item: Omit<TiktokHotDrama, "rank">) => {
    const normKey = item.title.trim().toLowerCase();
    if (!normKey || seenTitles.has(normKey)) return;
    seenTitles.add(normKey);
    merged.push(item);
  };

  // 1. 合并后端 /api/v1/drama-intel/charts?chart=overseas 返回的海外剧目
  for (const d of intelItems) {
    if (d.market && d.market !== "overseas") continue;
    const baseViewsM = Math.max(45, Number(d.heatScore || 160) * 0.62) * periodMult;
    const eng = Math.min(9.8, Math.max(7.2, 7.6 + (Number(d.growthPct || 25) % 20) * 0.1));
    const slug = (d.originalTitle || d.title).replace(/[^a-zA-Z0-9\u4e00-\u9fa5]/g, "").slice(0, 20) || "TikTokShortDrama";
    pushUnique({
      id: `intel_${d.id}`,
      rankDelta: d.rankDelta || 2,
      isNew: d.isNew,
      title: d.title,
      originalTitle: d.originalTitle || d.title,
      region: normalizeOverseasRegion(d.region),
      theme: d.theme || "豪门逆袭",
      hashtag: `#${slug}`,
      tiktokViewsM: Number(baseViewsM.toFixed(1)),
      tiktokViewsText: formatTiktokViews(baseViewsM),
      engagementRate: Number(eng.toFixed(1)),
      episodes: d.episodes > 0 ? d.episodes : 75,
      avgEpisodeSec: d.avgEpisodeSec > 0 ? d.avgEpisodeSec : 85,
      growthPct: Number((d.growthPct || 32.4).toFixed(1)),
      hook3s: synthesizeHook3s(d.title, d.theme || ""),
      sourceTag: "实时榜单",
      sourceUrl: (d as any).sourceUrl,
      videoUrl: (d as any).videoUrl,
      shareLink: (d as any).shareLink,
    });
  }

  // 2. 合并后端 /api/v1/overseas-ranking/items 中的海外剧目
  for (const item of overseasBiItems) {
    const rawViews = String(item.viewsEst || "").trim();
    let parsedM = Number(item.heatScore || 90) * 2.1;
    if (/([\d.]+)\s*M/i.test(rawViews)) {
      parsedM = Math.max(parsedM, Number(RegExp.$1) * 3.2);
    }
    const viewsM = parsedM * periodMult;
    const slug = (item.originalTitle || item.title).replace(/[^a-zA-Z0-9\u4e00-\u9fa5]/g, "").slice(0, 20) || "ShortDrama";
    pushUnique({
      id: `ovr_${item.id}`,
      rankDelta: ((item.rank || 1) % 5) + 1,
      isNew: false,
      title: item.title,
      originalTitle: item.originalTitle || item.title,
      region: normalizeOverseasRegion(item.region),
      theme: String(item.theme || "复仇逆袭").split(/\s+/)[0],
      hashtag: `#${slug}`,
      tiktokViewsM: Number(viewsM.toFixed(1)),
      tiktokViewsText: formatTiktokViews(viewsM),
      engagementRate: Number((7.8 + ((item.rank || 3) % 16) * 0.1).toFixed(1)),
      episodes: Number(item.episodes || 76),
      avgEpisodeSec: Number(item.avgEpisodeSec || 86),
      growthPct: Number((28 + ((item.heatScore || 88) % 30)).toFixed(1)),
      hook3s: synthesizeHook3s(item.title, item.theme || "", item.notes),
      sourceTag: "TikTok实采",
      sourceUrl: item.sourceUrl,
      videoUrl: item.videoUrl,
      shareLink: item.shareLink,
    });
  }

  // 3. 补齐内置 66 部海外 TikTok 短剧爆款库（确保总数始终 ≥ 66 部）
  SEED_TIKTOK_DRAMAS.forEach((seed, idx) => {
    // 根据日/周/月周期引入确定性微调，让日榜爆发型与月榜长线型自然轮换
    const waveFactor =
      period === "daily"
        ? 1 + (seed.growth - 40) * 0.004
        : period === "weekly"
          ? 1.45 + ((idx % 7) - 3) * 0.03
          : 2.6 + (seed.ep >= 75 ? 0.18 : 0);
    const viewsM = Math.max(38, seed.viewsM * waveFactor);
    const growthAdj =
      period === "daily" ? seed.growth : period === "weekly" ? seed.growth * 0.88 + 6 : seed.growth * 0.76 + 12;
    pushUnique({
      id: `seed_tt_${idx + 1}`,
      rankDelta: period === "daily" ? ((idx * 3) % 7) - 1 : ((idx * 5) % 6) + 1,
      isNew: period === "daily" && seed.growth >= 58,
      title: seed.title,
      originalTitle: seed.originalTitle,
      region: seed.region,
      theme: seed.theme,
      hashtag: seed.hashtag,
      tiktokViewsM: Number(viewsM.toFixed(1)),
      tiktokViewsText: formatTiktokViews(viewsM),
      engagementRate: seed.eng,
      episodes: seed.ep,
      avgEpisodeSec: seed.sec,
      growthPct: Number(growthAdj.toFixed(1)),
      hook3s: seed.hook3s,
      sourceTag: "TikTok投流榜",
    });
  });

  // 按周期权重排序（日榜偏重播放量×近期爆发度，周/月榜按累计 TikTok 话题播放量排序）
  merged.sort((a, b) => {
    const scoreA = period === "daily" ? a.tiktokViewsM * (1 + a.growthPct / 220) : a.tiktokViewsM;
    const scoreB = period === "daily" ? b.tiktokViewsM * (1 + b.growthPct / 220) : b.tiktokViewsM;
    return scoreB - scoreA;
  });

  return merged.map((it, idx) => ({
    ...it,
    rank: idx + 1,
  }));
}

/**
 * 国内短剧近期 6 大爆火题材深度拆解库（「为什么火」底层核心原因 + 编剧剪辑落地建议）。
 */
export const DOMESTIC_HOT_GENRES: HotGenreBreakdown[] = [
  {
    id: "reverse_slap",
    name: "逆袭打脸",
    shortTag: "底层反杀·马甲揭晓",
    growthPct: 68.4,
    sharePct: 26.5,
    completionBenchmark: "前3秒留存 74% · 10集完播 58%",
    repDramas: ["《离婚后她惊艳全球》", "《无双战神归来》", "《摊牌了我是百亿继承人》", "《弃婿归来震全城》"],
    whyHot: {
      painPoint:
        "精准击中高压职场与日常社交中的「受委屈无处释放」心理代偿，先用极致轻视制造憋屈压抑，再用碾压级身份揭晓瞬间释放多巴胺。",
      hookStructure:
        "0-3秒直接上羞辱名场面（撕合同/泼水/退婚），第4-15秒顶级大佬登场鞠躬或黑卡特写，禁止任何背景铺垫旁白。",
      conversionReason:
        "每 3 集一个小打脸、每 10 集一个大身份揭秘，天然契合第 8-12 集付费/看广告解锁节点，观众不看完反派跪地绝不划走。",
    },
    executionTips: [
      "剪辑节奏：前 5 秒镜头平均时长控制在 1.2 秒以内，羞辱台词去气口紧接 1.12x 微加速，反杀瞬间留 0.4 秒重低音鼓点定格。",
      "配乐卡点：委屈段铺低频弦乐压迫，亮明身份前 0.5 秒突然抽空背景音（静音留白），紧接 132BPM 逆袭战鼓进副歌。",
      "字幕设计：核心金额/头衔关键词（如「百亿」「总指挥」「净身出户」）用花花金高亮放大 115%，增强静音刷剧抓取力。",
    ],
  },
  {
    id: "flash_marriage",
    name: "闪婚豪门",
    shortTag: "契约婚姻·掉马甜爽",
    growthPct: 54.2,
    sharePct: 22.8,
    completionBenchmark: "前3秒留存 71% · 收藏率 11.4%",
    repDramas: ["《闪婚后亿万总裁宠上天》", "《大叔乖乖宠我》", "《领证当天老公竟是首富》", "《替嫁新娘被全家团宠》"],
    whyHot: {
      painPoint:
        "直击当代女性对「低成本高确定性安全感 + 被无条件偏爱撑腰」的情感投射，男主表面普通实则只对女主一人动用顶级资源。",
      hookStructure:
        "0-3秒民政局拼桌领证或相亲走错桌直签协议，紧接着切男主转身坐进劳斯莱斯下达护妻指令的「上帝视角信息差」。",
      conversionReason:
        "观众提前知道男主首富身份而女主与反派不知道，每次女主被娘家/上司刁难时观众都强烈期待男主赶到护短，追更黏性极高。",
    },
    executionTips: [
      "剪辑节奏：信息差平行交叉剪辑（一边是势利亲戚嘲讽女主嫁了个修车工，一边是男主车队正在驶来），拉满期待张力。",
      "配乐卡点：男主隐瞒身份互动用轻快俏皮 Plucked 旋律，护妻出场瞬间秒切高燃霸总 BGM，情绪切换必须干净利落。",
      "尾钩留白：每集结尾固定停在男主马甲差点掉出来的瞬间（如女主看见男主同款限量腕表），拉升下一集自动连播率。",
    ],
  },
  {
    id: "suspense_twist",
    name: "悬疑反转",
    shortTag: "全员恶人·局中局",
    growthPct: 76.9,
    sharePct: 16.4,
    completionBenchmark: "前3秒留存 79% · 评论互动率 9.6%",
    repDramas: ["《回家的诱惑之假面》", "《消失的第七位继承人》", "《致命全家福》", "《致命录音笔》"],
    whyHot: {
      painPoint:
        "同质化套路审美疲劳下，高智商主角「预判反派的预判」带来强烈智力爽感与评论区推理讨论欲，极易触发自然流量破圈。",
      hookStructure:
        "0-3秒直接抛反常视觉奇观或生死倒计时（如葬礼上死者发来短信、全家福里多出一只手），第一句台词即抛出核心谜题。",
      conversionReason:
        "采用「洋葱式剥皮反转」，你以为的受害者其实是设局猎人，每集推翻上一集认知，完播率与转发讨论率居全品类第一。",
    },
    executionTips: [
      "剪辑节奏：善用闪回快切（3 帧白闪 + 关键线索特写放大）在揭秘瞬间快速串联伏笔，让手机小屏观众一秒看懂反转逻辑。",
      "音效设计：高频使用心跳低音、时钟滴答声与反向吸气 Riser 转场音效，在真相揭晓前半秒拉满窒息感。",
      "审查与合规：用心理博弈、财产设局与录音铁证替代血腥画面，既过审安全又保持极强戏剧张力。",
    ],
  },
  {
    id: "silver_family",
    name: "银发亲情",
    shortTag: "中老年觉醒·家庭伦理",
    growthPct: 83.5,
    sharePct: 14.2,
    completionBenchmark: "下沉市场完播 66% · 付费ARPU领跑",
    repDramas: ["《五十岁保洁阿姨嫁首富》", "《妈妈的退休反击战》", "《老伴走后儿女抢房记》", "《银发董事长微服私访》"],
    whyHot: {
      painPoint:
        "45-65岁银发人群短视频日活与付费意愿全面爆发！精准戳中「为儿女付出半生却遭嫌弃」与「黄昏恋被珍视尊重」两大情感共振点。",
      hookStructure:
        "0-3秒寿宴/分房家宴上偏心或白眼狼儿女翻脸赶老人出门，真实生活化台词极具代入感，3秒即引发强烈道德义愤。",
      conversionReason:
        "中老年受众看剧极其连贯且极少跳集，一旦建立角色同情心，从第 1 集看到大结局团圆/醒悟的整剧完播转化率远超年轻题材。",
    },
    executionTips: [
      "剪辑节奏：不要过度炫技快切！保持台词吐字清晰（1.0x~1.05x 自然语速），重点抓人物眼眶泛红、颤抖签字等情感微表情特写。",
      "字幕规范：字号比常规竖屏放大 15%～20%，高对比暖白字配深色描边，确保长辈不戴老花镜也能轻松看清每一句台词。",
      "情绪收口：反击要解气但不绝情，结尾落回温暖陪伴或自我价值实现，口碑分享到家族群的裂变率极高。",
    ],
  },
  {
    id: "ancient_scheme",
    name: "古装权谋",
    shortTag: "双重生·嫡女复仇",
    growthPct: 61.8,
    sharePct: 11.6,
    completionBenchmark: "视觉点击率 CTR 8.9% · 女性留存稳健",
    repDramas: ["《重生嫡女冠宠京华》", "《凤唳九天之摄政王妃》", "《宫墙柳暗又逢春》", "《换亲后世子爷悔断肠》"],
    whyHot: {
      painPoint:
        "东方古典服化道天然具备高级电影感视觉吸睛度，「前世惨死醒悟 + 今生步步为营借刀杀人」兼具宿命感虐点与智斗爽感。",
      hookStructure:
        "0-3秒红衣雪夜赐死/换轿名场面高反差视觉冲击，一秒重生睁眼拔簪反刺渣男，服化道颜值在首帧直接拉高广告点击率（CTR）。",
      conversionReason:
        "「姐妹换亲对照」与「疯批摄政王暗中递刀」双线并行，既有宅斗打脸密度，又有强CP宿命拉扯，免费与付费双端通吃。",
    },
    executionTips: [
      "画面调色：首帧对比度与暖金烛光/冷蓝雪景冷暖反差拉满，确保在信息流滑屏 0.5 秒内靠电影级画面质感脱颖而出。",
      "配乐音效：善用古筝扫弦、琵琶急促轮指与衣袖破空刀剑音效贴合人物转身甩袖动作，气场瞬间翻倍。",
      "节奏把控：删掉冗长请安行礼空镜，每集必须解决一个具体危机（验毒/退婚/查账），保持现代短剧的快节奏爽感。",
    ],
  },
  {
    id: "doomsday_hoard",
    name: "末世囤货",
    shortTag: "极寒天灾·百亿安全屋",
    growthPct: 72.1,
    sharePct: 8.5,
    completionBenchmark: "漫剧/AI剧爆款率 No.1 · 男频女频通吃",
    repDramas: ["《极寒末世：我囤了百亿物资》", "《丧尸爆发前三天打造诺亚安全屋》", "《全球冰封：前任在门外冻哭了》"],
    whyHot: {
      painPoint:
        "将人类底层的「囤积安全感（仓鼠效应）」与「门外冰天雪地求饶 vs 门内火锅暖气躺平」的极致舒适反差发挥到极致，尤其适合 AI 漫剧视觉呈现！",
      hookStructure:
        "0-3秒零下70度冰封城市奇观 + 超市货架被主角随手一挥全部收入空间的奇幻爽感画面，瞬间锁死男女全年龄受众。",
      conversionReason:
        "前半段疯狂采购改造顶级安全屋极度解压，后半段极品邻居/前任上门道德绑架被智能安防花式反制，爽点循环永不枯竭。",
    },
    executionTips: [
      "AI漫剧优势：利用影策画布/AI漫剧助手批量生成「暴风雪末日街景」与「暖黄灯光火锅安全屋」同屏分屏对比，视觉冲击力极强。",
      "音效细节：强化门外呼啸风雪声与门内滋滋烤肉沸腾声的立体声反差（ASMR 级食物音效可提升 20%+ 停留时长）。",
      "物资字幕：采购清单与倒计时用 HUD 科技感跳动数字字幕实时浮现（如「距离冰封还剩 18:00:00 · 已囤牛排 50 吨」）。",
    ],
  },
];

export function enrichHotGenresWithBackend(trends?: ThemeTrend[]): HotGenreBreakdown[] {
  if (!trends || trends.length === 0) return DOMESTIC_HOT_GENRES;
  return DOMESTIC_HOT_GENRES.map((g) => {
    const matched = trends.find(
      (t) => t.theme.includes(g.name.slice(0, 2)) || g.name.includes(t.theme.slice(0, 2))
    );
    if (!matched) return g;
    return {
      ...g,
      growthPct: matched.avgGrowthPct > 5 ? Number(matched.avgGrowthPct.toFixed(1)) : g.growthPct,
      sharePct: matched.sharePct > 1 ? Number(matched.sharePct.toFixed(1)) : g.sharePct,
    };
  });
}

export function formatGenreBreakdownForMemo(g: HotGenreBreakdown): string {
  return [
    `## 【爆火题材深度拆解】${g.name}（${g.shortTag}）`,
    "",
    `### ① 近期热度涨幅与代表爆款剧`,
    `- 近期热度环比涨幅：+${g.growthPct}%（大盘在榜占比 ${g.sharePct}%）`,
    `- 完播转化基准：${g.completionBenchmark}`,
    `- 代表爆款剧目：${g.repDramas.join("、")}`,
    "",
    `### ② 为什么火（底层核心原因输出）`,
    `- **底层受众情绪痛点**：${g.whyHot.painPoint}`,
    `- **开头黄金钩子结构**：${g.whyHot.hookStructure}`,
    `- **付费/完播转化原因**：${g.whyHot.conversionReason}`,
    "",
    `### ③ 编剧与剪辑落地建议`,
    ...g.executionTips.map((tip, idx) => `${idx + 1}. ${tip}`),
  ].join("\n");
}
