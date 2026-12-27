package service

import (
	"sort"
	"strings"
)

// CertType describes one verification product the platform sells (for free or
// for money). A run of the platform ships 27 of them so an operator can enable
// the ones that match its community without writing code.
//
// Requirements are declarative: the submit handler walks them and refuses a
// request that cannot possibly pass review, which keeps the staff queue clean.
type CertType struct {
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Category    string   `json:"category"` // personal|professional|organization|platform
	Icon        string   `json:"icon"`     // short emoji-free glyph, rendered by the UI
	Summary     string   `json:"summary"`
	Requires    []string `json:"requires"`        // real_name|id_number|org_name|license|contact|link|domain|material
	Materials   []string `json:"materials"`       // suggested evidence kinds
	Badge       string   `json:"badge"`           // badge code granted on approval
	ValidMonths int      `json:"valid_months"`    // 0 = never expires
	RealName    bool     `json:"realname"`        // routes through the real-name provider
	AutoApprove bool     `json:"auto_approve"`    // only for zero-risk types
	OrgsOnly    bool     `json:"orgs_only"`       //
	SortOrder   int      `json:"sort_order"`      //
}

const (
	CertCategoryPersonal     = "personal"
	CertCategoryProfessional = "professional"
	CertCategoryOrganization = "organization"
	CertCategoryPlatform     = "platform"
)

// certTypes is the single source of truth for verification products. Order is
// display order; SortOrder lets an operator re-order later via settings.
var certTypes = []CertType{
	// ---- personal --------------------------------------------------------
	{Code: "real_name", Name: "实名认证", Category: CertCategoryPersonal, Icon: "本人", SortOrder: 10,
		Summary: "姓名 + 身份证号，一条基础认证，解锁提现、开播和认证申请资格。",
		Requires: []string{"real_name", "id_number", "consent"}, Materials: []string{"id_card"},
		Badge: "verified.real_name", ValidMonths: 0, RealName: true},
	{Code: "personal", Name: "个人认证", Category: CertCategoryPersonal, Icon: "个人", SortOrder: 20,
		Summary: "实名 + 社交主页或作品证明，主页显示个人认证标识。",
		Requires: []string{"real_name", "id_number", "link", "consent"}, Materials: []string{"id_card", "proof"},
		Badge: "verified.personal", ValidMonths: 24, RealName: true},
	{Code: "creator", Name: "创作者认证", Category: CertCategoryPersonal, Icon: "创作", SortOrder: 30,
		Summary: "持续产出原创内容，实名 + 三个作品链接即可申请。",
		Requires: []string{"real_name", "id_number", "link", "consent"}, Materials: []string{"proof"},
		Badge: "verified.creator", ValidMonths: 24, RealName: true},
	{Code: "expert", Name: "领域专家", Category: CertCategoryPersonal, Icon: "专家", SortOrder: 40,
		Summary: "在某一技术或行业领域有可查证的成果，需资质或作品佐证。",
		Requires: []string{"real_name", "id_number", "contact", "material", "consent"}, Materials: []string{"license", "proof"},
		Badge: "verified.expert", ValidMonths: 24, RealName: true},
	{Code: "student", Name: "学生认证", Category: CertCategoryPersonal, Icon: "学生", SortOrder: 50,
		Summary: "在校学生凭学生证或学信网截图认证，享受学生权益。",
		Requires: []string{"real_name", "id_number", "org_name", "material", "consent"}, Materials: []string{"proof"},
		Badge: "verified.student", ValidMonths: 12, RealName: true},

	// ---- professional ----------------------------------------------------
	{Code: "lawyer", Name: "律师认证", Category: CertCategoryProfessional, Icon: "律师", SortOrder: 110,
		Summary: "执业律师，凭法律职业资格证与执业证申请。",
		Requires: []string{"real_name", "id_number", "license", "material", "consent"}, Materials: []string{"license"},
		Badge: "verified.lawyer", ValidMonths: 24, RealName: true},
	{Code: "doctor", Name: "医师认证", Category: CertCategoryProfessional, Icon: "医师", SortOrder: 120,
		Summary: "执业医师，凭医师资格证与执业证申请，仅限科普，不构成诊疗建议。",
		Requires: []string{"real_name", "id_number", "license", "material", "consent"}, Materials: []string{"license"},
		Badge: "verified.doctor", ValidMonths: 24, RealName: true},
	{Code: "engineer", Name: "工程师认证", Category: CertCategoryProfessional, Icon: "工程", SortOrder: 130,
		Summary: "注册工程师或高级工程师职称，凭职称证书申请。",
		Requires: []string{"real_name", "id_number", "license", "material", "consent"}, Materials: []string{"license"},
		Badge: "verified.engineer", ValidMonths: 24, RealName: true},
	{Code: "teacher", Name: "教师认证", Category: CertCategoryProfessional, Icon: "教师", SortOrder: 140,
		Summary: "在职教师，凭教师资格证与在职证明申请。",
		Requires: []string{"real_name", "id_number", "license", "material", "consent"}, Materials: []string{"license", "proof"},
		Badge: "verified.teacher", ValidMonths: 24, RealName: true},
	{Code: "accountant", Name: "注册会计师", Category: CertCategoryProfessional, Icon: "会计", SortOrder: 150,
		Summary: "CPA / 税务师，凭执业证书申请。",
		Requires: []string{"real_name", "id_number", "license", "material", "consent"}, Materials: []string{"license"},
		Badge: "verified.accountant", ValidMonths: 24, RealName: true},
	{Code: "journalist", Name: "记者认证", Category: CertCategoryProfessional, Icon: "记者", SortOrder: 160,
		Summary: "新闻采编人员，凭记者证申请。",
		Requires: []string{"real_name", "id_number", "license", "material", "consent"}, Materials: []string{"license"},
		Badge: "verified.journalist", ValidMonths: 12, RealName: true},
	{Code: "investor", Name: "投资机构", Category: CertCategoryProfessional, Icon: "投资", SortOrder: 170,
		Summary: "持牌投资机构或基金，凭备案证明申请。",
		Requires: []string{"real_name", "id_number", "org_name", "license", "material", "consent"}, Materials: []string{"license"},
		Badge: "verified.investor", ValidMonths: 12, RealName: true},

	// ---- organization ----------------------------------------------------
	{Code: "enterprise", Name: "企业认证", Category: CertCategoryOrganization, Icon: "企业", SortOrder: 210,
		Summary: "营业执照 + 对公信息核验，主页显示企业蓝标。",
		Requires: []string{"org_name", "license", "contact", "material"}, Materials: []string{"license"},
		Badge: "verified.enterprise", ValidMonths: 24, OrgsOnly: true},
	{Code: "official", Name: "官方机构", Category: CertCategoryOrganization, Icon: "官方", SortOrder: 220,
		Summary: "政府机关、事业单位或公共机构，凭公函或官网邮箱域名申请。",
		Requires: []string{"org_name", "contact", "domain", "material"}, Materials: []string{"license", "proof"},
		Badge: "verified.official", ValidMonths: 36, OrgsOnly: true},
	{Code: "media", Name: "媒体认证", Category: CertCategoryOrganization, Icon: "媒体", SortOrder: 230,
		Summary: "报社、电视台、网媒，凭出版或备案许可申请。",
		Requires: []string{"org_name", "license", "contact", "material"}, Materials: []string{"license"},
		Badge: "verified.media", ValidMonths: 24, OrgsOnly: true},
	{Code: "school", Name: "学校认证", Category: CertCategoryOrganization, Icon: "学校", SortOrder: 240,
		Summary: "各级学校与教育培训机构，凭办学许可申请。",
		Requires: []string{"org_name", "license", "contact", "material"}, Materials: []string{"license"},
		Badge: "verified.school", ValidMonths: 36, OrgsOnly: true},
	{Code: "hospital", Name: "医院认证", Category: CertCategoryOrganization, Icon: "医院", SortOrder: 250,
		Summary: "医疗机构，凭执业许可证申请。",
		Requires: []string{"org_name", "license", "contact", "material"}, Materials: []string{"license"},
		Badge: "verified.hospital", ValidMonths: 24, OrgsOnly: true},
	{Code: "ngo", Name: "公益组织", Category: CertCategoryOrganization, Icon: "公益", SortOrder: 260,
		Summary: "基金会、社会团体、公益项目，凭登记证书申请。",
		Requires: []string{"org_name", "license", "contact", "material"}, Materials: []string{"license"},
		Badge: "verified.ngo", ValidMonths: 24, OrgsOnly: true},
	{Code: "brand", Name: "品牌认证", Category: CertCategoryOrganization, Icon: "品牌", SortOrder: 270,
		Summary: "品牌方或授权代理，凭商标注册证与授权书申请。",
		Requires: []string{"org_name", "license", "contact", "material"}, Materials: []string{"license", "proof"},
		Badge: "verified.brand", ValidMonths: 24, OrgsOnly: true},
	{Code: "startup", Name: "创业团队", Category: CertCategoryOrganization, Icon: "创业", SortOrder: 280,
		Summary: "早期团队，凭营业执照或融资证明申请。",
		Requires: []string{"org_name", "contact", "material"}, Materials: []string{"proof"},
		Badge: "verified.startup", ValidMonths: 12, OrgsOnly: true},

	// ---- platform --------------------------------------------------------
	{Code: "official_account", Name: "平台官方号", Category: CertCategoryPlatform, Icon: "官号", SortOrder: 310,
		Summary: "由站点运营团队人工开通，用于发布公告。",
		Requires: []string{"org_name"}, Badge: "verified.official_account", ValidMonths: 0},
	{Code: "streamer", Name: "主播认证", Category: CertCategoryPlatform, Icon: "主播", SortOrder: 320,
		Summary: "稳定开播、无违规记录，实名后由运营开通。",
		Requires: []string{"real_name", "id_number", "consent"}, Materials: []string{"id_card"},
		Badge: "verified.streamer", ValidMonths: 12, RealName: true},
	{Code: "community", Name: "社区共建者", Category: CertCategoryPlatform, Icon: "共建", SortOrder: 330,
		Summary: "长期贡献内容、组织活动或参与治理的成员。",
		Requires: []string{"real_name", "id_number", "material", "consent"}, Materials: []string{"proof"},
		Badge: "verified.community", ValidMonths: 12, RealName: true},
	{Code: "developer", Name: "开发者认证", Category: CertCategoryPlatform, Icon: "开发", SortOrder: 340,
		Summary: "插件或主题作者，凭已发布作品申请。",
		Requires: []string{"real_name", "id_number", "link", "consent"}, Materials: []string{"proof"},
		Badge: "verified.developer", ValidMonths: 24, RealName: true},
	{Code: "partner", Name: "合作伙伴", Category: CertCategoryPlatform, Icon: "合作", SortOrder: 350,
		Summary: "渠道、生态或联合运营伙伴，由运营团队审核。",
		Requires: []string{"org_name", "contact", "material"}, Materials: []string{"proof"},
		Badge: "verified.partner", ValidMonths: 12, OrgsOnly: true},
	{Code: "vendor", Name: "商家认证", Category: CertCategoryPlatform, Icon: "商家", SortOrder: 360,
		Summary: "市场（Marketplace）售卖者，需企业资质与结算信息。",
		Requires: []string{"org_name", "license", "contact", "material"}, Materials: []string{"license"},
		Badge: "verified.vendor", ValidMonths: 24, OrgsOnly: true},
	{Code: "event_host", Name: "活动主办", Category: CertCategoryPlatform, Icon: "活动", SortOrder: 370,
		Summary: "举办线下聚会或线上赛事的组织者。",
		Requires: []string{"org_name", "contact", "material"}, Materials: []string{"proof"},
		Badge: "verified.event_host", ValidMonths: 6, OrgsOnly: true},
	{Code: "moderator_team", Name: "版主团队", Category: CertCategoryPlatform, Icon: "版主", SortOrder: 380,
		Summary: "版块志愿管理者，由运营按版块授予。",
		Requires: []string{"real_name", "id_number", "consent"}, Badge: "verified.moderator_team", ValidMonths: 12, RealName: true},
}

var certTypeIndex = func() map[string]CertType {
	m := make(map[string]CertType, len(certTypes))
	for _, t := range certTypes {
		m[t.Code] = t
	}
	return m
}()

// legacyCertTypes keeps the 1.0 payloads (personal|streamer|official|enterprise)
// working: they map onto their modern equivalents.
var legacyCertTypes = map[string]string{
	"official": "official",
}

// CertTypeByCode resolves a code, including the 1.0 aliases.
func CertTypeByCode(code string) (CertType, bool) {
	code = strings.ToLower(strings.TrimSpace(code))
	if t, ok := certTypeIndex[code]; ok {
		return t, true
	}
	if mapped, ok := legacyCertTypes[code]; ok {
		if t, ok := certTypeIndex[mapped]; ok {
			return t, true
		}
	}
	return CertType{}, false
}

// CertTypes returns the catalogue in display order.
func CertTypes() []CertType {
	out := append([]CertType(nil), certTypes...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].SortOrder < out[j].SortOrder })
	return out
}

// CertCategories summarises the catalogue for the public picker.
func CertCategories() []map[string]interface{} {
	counts := map[string]int{}
	for _, t := range certTypes {
		counts[t.Category]++
	}
	labels := []struct{ Code, Name, Note string }{
		{CertCategoryPersonal, "个人认证", "证明你是真实、可追溯的个人"},
		{CertCategoryProfessional, "职业资质", "律师、医师、教师等执业身份"},
		{CertCategoryOrganization, "机构认证", "企业、媒体、学校、公益组织"},
		{CertCategoryPlatform, "平台角色", "官方号、主播、开发者、商家等"},
	}
	out := make([]map[string]interface{}, 0, len(labels))
	for _, l := range labels {
		out = append(out, map[string]interface{}{"code": l.Code, "name": l.Name, "note": l.Note,
			"count": counts[l.Code]})
	}
	return out
}

// validateCertInput enforces the declarative requirements before the request
// reaches a human reviewer.
func validateCertInput(t CertType, in CertificationInput) error {
	has := func(name string) bool {
		for _, r := range t.Requires {
			if r == name {
				return true
			}
		}
		return false
	}
	if has("consent") && !in.Consent {
		return Invalid("you must accept the real-name verification agreement")
	}
	if has("real_name") {
		if !validPersonName(in.RealName) {
			return Invalid("%s requires a real name of 2-32 characters", t.Name)
		}
	}
	if has("id_number") && !validIDNumber(in.IDNumber) {
		return Invalid("%s requires a valid 18-digit id number", t.Name)
	}
	if has("org_name") && len([]rune(strings.TrimSpace(in.OrgName))) < 2 {
		return Invalid("%s requires the organisation name", t.Name)
	}
	if has("license") && strings.TrimSpace(in.Extra["license_no"]) == "" {
		return Invalid("%s requires the licence or registration number", t.Name)
	}
	if has("contact") && !looksLikeContact(in.Contact) {
		return Invalid("%s requires a reachable phone or email", t.Name)
	}
	if has("link") && !looksLikeURL(in.Extra["link"]) {
		return Invalid("%s requires a public profile or work link", t.Name)
	}
	if has("domain") && !looksLikeDomain(in.Extra["domain"]) {
		return Invalid("%s requires an official domain", t.Name)
	}
	return nil
}

func validPersonName(name string) bool {
	name = strings.TrimSpace(name)
	n := len([]rune(name))
	if n < 2 || n > 32 {
		return false
	}
	for _, r := range name {
		if r == '<' || r == '>' || r == '\n' || r == '\t' {
			return false
		}
	}
	return true
}

func looksLikeContact(v string) bool {
	v = strings.TrimSpace(v)
	if len(v) < 6 || len(v) > 120 {
		return false
	}
	if strings.Contains(v, "@") {
		return emailRe.MatchString(v)
	}
	digits := 0
	for _, r := range v {
		if r >= '0' && r <= '9' {
			digits++
		} else if r != '+' && r != '-' && r != ' ' {
			return false
		}
	}
	return digits >= 7
}

func looksLikeURL(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" || len(v) > 300 {
		return false
	}
	if !strings.HasPrefix(v, "https://") && !strings.HasPrefix(v, "http://") {
		return false
	}
	return strings.Contains(v, ".")
}

func looksLikeDomain(v string) bool {
	v = strings.TrimSpace(strings.ToLower(v))
	if len(v) < 4 || len(v) > 120 {
		return false
	}
	if strings.ContainsAny(v, " /\\@<>\"'") {
		return false
	}
	parts := strings.Split(v, ".")
	if len(parts) < 2 {
		return false
	}
	for _, p := range parts {
		if p == "" || len(p) > 63 {
			return false
		}
		for _, r := range p {
			if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '-' {
				return false
			}
		}
	}
	return true
}

func certTypeOrFail(code string) (CertType, error) {
	t, ok := CertTypeByCode(code)
	if !ok {
		return CertType{}, Invalid("unknown certification type %q", code)
	}
	return t, nil
}

func certLabel(code string) string {
	if t, ok := CertTypeByCode(code); ok {
		return t.Name
	}
	return code
}
