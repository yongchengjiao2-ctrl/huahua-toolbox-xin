package adminaccess

import "net/http"

// PointsBilling 是积分收费开关（HC-28）。能看价格的岗位可以查看，只有站长能切换。
const PointsBilling = "/api/v1/webmaster/points-billing"

func init() { rules[PointsBilling] = rule{"finance ai", "GET"} }

// PointsBillingDiff 记录开关切换前后的状态。
func PointsBillingDiff(r *http.Request, before, after bool) {
	name := func(on bool) string {
		if on {
			return "积分收费：开"
		}
		return "积分收费：关"
	}
	if s := scoped(r); s != nil {
		s.diff = Diff{Before: name(before), After: name(after)}
	}
}
