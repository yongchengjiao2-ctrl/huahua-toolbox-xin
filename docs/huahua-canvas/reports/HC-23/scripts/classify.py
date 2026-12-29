import json,glob,re,sys,collections
sys.argv=['x','light',sys.argv[1] if len(sys.argv)>1 else 'crawl']
exec(open('/tmp/claude-0/s/167953626408/scratchpad/par/cmp.py').read().split("u,h=load")[0])
R=[('噪声',r'^(#|刚刚|# 分钟前|.*更新于.*|\[aria-label\] (close|Close|关闭|loading|ellipsis|down|left|right)|关闭|Close|·|/|-|—|约|ID|.*usr_ID.*|.*ms|.*设备.*|正在此画布协作|此窗口|在线|正在.*|\[aria-label\] 正在.*|\[title\] 正在.*|.*已同步.*|.*诊断编号.*|DIAG.*|.*封面(加载失败|暂不可用).*|.*推荐[甲乙]my.*|\[title\] (上|下)一页|.* # #.*|今日不再提醒|关闭本次|系统公告|对照公告|平台通知|这是两边相同的公告。|# 条当前公告)$'),
('花花新增',r'花花素材库|资产与 Skill 库|旧版画布|旧数据|关于与开源|常用模型|花花工具箱|工具箱|取消任务|花花官方|花花积分'),
('统一管理',r'充值|兑换|积分中心|订单|套餐|存储空间|冻结|密码|邮箱|邮件|消费日报|日报|团队邀请|邀请|创建空间|创建小组|所有者|管理员|个人渠道|渠道与存储|渠道|模型服务|额度|身份|绑定|空间管理|转让|解散|退出团队|密钥|API Key|Base URL|收支|账户安全|账号'),
('计费显示',r'积分|预估|预计|消耗|\[aria-label\] 发送|\[title\] 发送|\[aria-label\] 生成$'),
('昵称',r'小影|花花助手|电商 Agent|小夜')]
def why(t):
    for n,p in R:
        if re.search(p,t):return n
u,h=load('up'),load('hh');C=collections.Counter();left=[];ok=0
only=[]
for k in list(u)+[x for x in h if x not in u]:
    a,b=u.get(k),h.get(k)
    if not a or not b:
        r=a or b
        if r.get('miss') or 'buttons' in r:continue
        page=k.split('~')[0]
        if (page in PAGES if (PAGES:={x.split('~')[0] for x in u}&{x.split('~')[0] for x in h}) else 0):only.append(('上游' if a else '花花',k,r.get('err','')))
        continue
    f='buttons' if 'buttons' in a else 'add';ta,tb=[n(x) for x in a.get(f,[])],[n(x) for x in b.get(f,[])]
    x=[('上',t) for t in dict.fromkeys(ta) if t not in tb]+[('花',t) for t in dict.fromkeys(tb) if t not in ta]
    e=[t for t in b.get('errs',[]) if n(t) not in map(n,a.get('errs',[]))]
    rest=[]
    for s_,t in x:
        w=why(t);C[w or '未归类']+=1
        if not w:rest.append(s_+':'+t[:60])
    if not rest and not e:ok+=1
    else:left.append((k,rest,e))
print('状态数',ok+len(left),'全部归类',ok,dict(C))
for k,r,e in left:print('##',k,(' ¦ '.join(r))[:420],e[:4] if e else '')
print('--- 只有一边');
for o in only:print(*o)
