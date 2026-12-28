package soundgw

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/auth"
	"huahua-toolbox/core-engine/internal/cutgw"
	"huahua-toolbox/core-engine/internal/membership"
	"huahua-toolbox/core-engine/internal/sfxseed"
)

// 两个前缀都比 cutgw 的 /api/v1/cut/ 更具体，路由会先匹配到这里，cutgw 的锁不受影响。
const (
	UserPrefix  = "/api/v1/cut/sound/"
	AdminPrefix = "/api/v1/cut/admin/sound/"
)

// Account 是发请求的人。Super 只给站长本人，不给分配了岗位的员工。
type Account struct {
	ID           string
	Admin, Super bool
}

// Options 由调用方接好依赖。cmd/sound-mock 和正式服务用同一个 New。
type Options struct {
	Dir       string // 本功能自己的数据目录
	MasterKey string // 为空时在 Dir 生成本机密钥
	Members   *membership.Engine
	User      func(*http.Request) (Account, bool)
	FindUser  func(id string) (name string, active bool)
	// OpenJobs 建立任务库。为 nil 表示生成服务还没接入，此时不能开放。
	// provider 每次调用供应商前现取，换密钥立即生效。
	OpenJobs func(dir string, ledger Ledger, provider func() ProviderConfig) (Jobs, error)
	// CheckStorage 给后台检测用，返回的文字会直接显示，不能带密钥、地址或供应商原文。
	CheckStorage func(context.Context, ProviderConfig) CheckResult
	// StorageReady 表示服务器已用环境变量接好旧的暂存服务。
	StorageReady func() bool
}

type Service struct {
	opt     Options
	store   *store
	jobs    Jobs
	conf    atomic.Pointer[snapshot]
	gate    sync.RWMutex // 建单和改配置互斥
	uploads chan struct{}
}

// New 只建立服务，不注册路由。任务库会在这里打开，未完成的单由它自己恢复，和开关无关。
func New(opt Options) (*Service, error) {
	if opt.Members == nil || opt.User == nil || opt.Dir == "" {
		return nil, errors.New("声音设计缺少依赖")
	}
	st, err := openStore(opt.Dir, opt.MasterKey)
	if err != nil {
		return nil, err
	}
	s := &Service{opt: opt, store: st, uploads: make(chan struct{}, 8)}
	c, err := st.loadSettings()
	if err != nil {
		st.db.Close()
		return nil, err
	}
	s.conf.Store(c)
	if opt.OpenJobs != nil {
		l := &ledger{db: st.db, b: cutgw.MembershipBilling{E: opt.Members}}
		if s.jobs, err = opt.OpenJobs(opt.Dir, l, s.ProviderConfig); err != nil {
			st.db.Close()
			return nil, err
		}
	}
	return s, nil
}

func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc(UserPrefix, s.serveUser)
	mux.HandleFunc(AdminPrefix, s.serveAdmin)
}

// Close 先停任务再关账本，停的过程中可能还要结算。
func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	var err error
	if s.jobs != nil {
		err = s.jobs.Close()
	}
	return errors.Join(err, s.store.db.Close())
}

// Mount 接到正式服务。没有任何环境变量或参数能在这里换成模拟供应商。
func Mount(mux *http.ServeMux, dataDir string, users *auth.Service, members *membership.Engine) (*Service, error) {
	opt := Options{
		Dir: filepath.Join(dataDir, "sound-design"), MasterKey: os.Getenv("HUAHUA_MASTER_KEY"), Members: members, StorageReady: sfxseed.VideoEnabled,
		User: func(r *http.Request) (Account, bool) {
			token := auth.ExtractTokenFromRequest(r)
			if token == "" {
				return Account{}, false
			}
			_, u, err := users.AuthenticateToken(token)
			if err != nil || u == nil {
				return Account{}, false
			}
			super := u.Role == auth.RoleAdmin
			return Account{ID: u.ID, Super: super, Admin: super || adminaccess.Granted(r, u.ID)}, true
		},
		FindUser: func(id string) (string, bool) {
			u, ok := users.FindUser(id)
			if !ok || u.ID != id {
				return "", false
			}
			name := u.DisplayName
			if name == "" {
				name = u.Username
			}
			return name, u.Status == auth.StatusActive
		},
	}
	connectPipeline(&opt)
	s, err := New(opt)
	if err != nil {
		return nil, err
	}
	s.Register(mux)
	return s, nil
}

// connectPipeline 接 SD-01 的生成服务：合并后在这里填 OpenJobs 和 CheckStorage。
// 没填之前后台会显示「生成服务还没有接入」，不能切到测试或正式。
func connectPipeline(*Options) {}
