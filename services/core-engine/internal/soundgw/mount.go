package soundgw

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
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

type User struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
}

// PipelineDeps 是交给生成服务的东西。
type PipelineDeps struct {
	Dir    string
	Key    []byte // 32 字节，加密任务内容和声音
	Ledger Ledger
	// Provider 每次调用供应商前现取，换密钥立即生效。
	Provider func() ProviderConfig
	Cost     func() Cost
}

// ServiceOptions 由调用方接好依赖。cmd/sound-mock 和正式服务用同一个 New。
type ServiceOptions struct {
	Dir       string // 本功能自己的数据目录
	MasterKey string // 为空时在 Dir 生成本机密钥
	Members   *membership.Engine
	User      func(*http.Request) (Account, bool)
	FindUser  func(id string) (u User, active bool)
	ListUsers func() []User // 启用的账号
	// OpenJobs 建立任务库。为 nil 表示生成服务还没接入，此时不能开放。
	OpenJobs func(PipelineDeps) (Jobs, error)
	// CheckStorage 给后台检测用，返回的文字会直接显示，不能带密钥、地址或供应商原文。
	CheckStorage func(context.Context, StorageConfig) CheckResult
	// Warnings 是要在后台提醒站长的情况，中文短句。
	Warnings func() []string
	// StorageReady 表示服务器已用环境变量接好旧的暂存服务。
	StorageReady func() bool
}

type Service struct {
	opt     ServiceOptions
	store   *store
	jobs    Jobs
	conf    atomic.Pointer[snapshot]
	gate    sync.RWMutex // 建单和改配置互斥
	uploads chan struct{}
}

// New 只建立服务，不注册路由。任务库会在这里打开，未完成的单由它自己恢复，和开关无关。
func New(opt ServiceOptions) (*Service, error) {
	if opt.Members == nil || opt.User == nil || opt.Dir == "" {
		return nil, errors.New("声音设计缺少依赖")
	}
	st, err := openBilling(opt.Dir, opt.MasterKey)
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
		if s.jobs, err = opt.OpenJobs(PipelineDeps{Dir: opt.Dir, Key: st.jobKey, Ledger: l, Provider: s.ProviderConfig, Cost: s.cost}); err != nil {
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
// pipeline 正常为 nil；只有测试代码会传入，用来接内存里的任务库。
func Mount(mux *http.ServeMux, dataDir string, users *auth.Service, members *membership.Engine, pipeline func(*ServiceOptions)) (*Service, error) {
	opt := ServiceOptions{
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
		FindUser: func(id string) (User, bool) {
			u, ok := users.FindUser(id)
			if !ok || u.ID != id {
				return User{}, false
			}
			return User{u.ID, u.Username, u.DisplayName}, u.Status == auth.StatusActive
		},
		ListUsers: func() (out []User) {
			for _, u := range users.ListUsers() {
				if u.Status == auth.StatusActive {
					out = append(out, User{u.ID, u.Username, u.DisplayName})
				}
			}
			return out
		},
	}
	if pipeline == nil {
		pipeline = connectPipeline
	}
	pipeline(&opt)
	s, err := New(opt)
	if err != nil {
		return nil, err
	}
	s.Register(mux)
	return s, nil
}

// connectPipeline 接真的供应商、临时存放和任务库。
func connectPipeline(opt *ServiceOptions) {
	var stage *Stage
	opt.CheckStorage = CheckStorage
	opt.Warnings = func() []string {
		if stage == nil || stage.Overdue() == 0 {
			return nil
		}
		return []string{"有 " + strconv.Itoa(stage.Overdue()) + " 个临时画面到期还没删掉，正在重试，暂停接收新的画面"}
	}
	opt.OpenJobs = func(d PipelineDeps) (Jobs, error) {
		stage = NewStage(func() StorageConfig { return d.Provider().Storage })
		j, err := NewJobs(Options{Dir: d.Dir, Key: d.Key, Provider: NewProvider(d.Provider, stage), Ledger: d.Ledger, Cost: d.Cost})
		if err != nil {
			return nil, errors.Join(err, stage.Close())
		}
		return stagedJobs{j, stage}, nil
	}
}

// stagedJobs 保证先停任务，再停临时存放的清理。
type stagedJobs struct {
	Jobs
	stage *Stage
}

func (j stagedJobs) Close() error { return errors.Join(j.Jobs.Close(), j.stage.Close()) }
