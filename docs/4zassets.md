# 4zassets 机制

本文件随实现更新：每个包落地时补它的一节，写输入、输出、判定规则与已知限制。只写当前实现。

## 与账本的关系

- 事实只在外壳 4zrcin 的项目账本里。host 与 service 事实写入时镜像进资产库，条目带来源项目、事实 ID、断言版本与证据引用列表（JSON 数组，调用方给什么原样存什么）；镜像只有事实到资产库一个方向。
- 资产库里的东西要成为项目里的事实，走外壳现有的导入入口。
- 事实撤回不移除资产，只更新这条来源的状态。

## 单位（store）

单位是操作员定义的归属组（子公司、部门、业务线），挂在资产上；删除单位时若仍有资产挂靠则拒绝（`ErrUnitInUse`），摘净才能删。归属只有显式指派一条路（`SetAssetUnit`，0 清除），没有规则自动归属；资产不挂单位的行 `unit_id` 为 NULL。资产挂了哪个单位，挂在该资产上的漏洞即归属该单位——漏洞不在本仓，不加第二个归属字段。

- `CreateUnit(name)`：名字归一化（去首尾空白、内部空白折叠成一个空格），归一化后同名报 `ErrUnitExists`，空名报错；归一化名即身份。
- `Units()`：全部单位带直接挂靠计数，按名排序。
- `DeleteUnit(id)` / `SetAssetUnit(assetID, unitID)`：见上；资产或单位不存在各报 `ErrUnitNotFound` / `ErrAssetNotFound`。
- 查询语言字段 `unit`（string）：`= 模糊 / == 精确 / != 排除`，按单位名匹配；未归属的行不在任何 unit 谓词里（NULL 三值逻辑，与 attrs 字段同口径）。单位名不进裸词检索。

## 实体模型（model）

六个封闭实体类型：根域名 `root_domain`、子域名 `subdomain`、IP `ip`、服务 `service`、应用 `app`、端点 `endpoint`（类型字符串与参考源 assets.type 列相同）。实体只能经构造函数产生；字段全不导出，包外的零值实体键为空段，不与任何构造出的键冲突。归一化失败的输入返回带字段名的错误（如 `domain %q：…`），不丢弃、不改写。调用方只交原始信息，去重键与上级由程序算出。

### 归一化规则

- 域名：去首尾空白、转小写、去一个末尾点；含非 ASCII 字符的标签转 punycode（RFC 3492，本仓自实现编码器，见下），unicode 名与其 xn-- 名是同一个键；每个标签做基本校验（非空、不超过 63 字符、只含字母数字连字符下划线）。校验在转码之后执行，所以转码后超长的标签同样被拒；转码失败（含非法 punycode 输入、超长标签）返回错误。
- IP：经 `net.IP` 规范化（IPv6 压缩、v4 映射形式折叠成点分十进制）；前导零八位组等非法写法报错。
- HTTP 服务：身份只取协议、主机与有效端口——端口缺省时按 scheme 补 443/80，显式写的默认端口与省略写法是同一个服务；路径与查询串不参与身份。`URL()` 返回规范化基址（默认端口省略，不含路径与查询串）。
- 非 HTTP 服务：服务名去空白转小写，**允许为空**——端口开着但服务未识别是真实状态（外壳的扫描服务事实标题只有 `host:port`）；去重键保留空的末段，显示标签回退为 `host:port`。已知限制：同一 `host:port` 的未命名行与将来的命名行是两条资产。
- 端点：方法转大写；源（origin）与服务的基址同一写法（默认端口省略），所以 `:443` 与省略写法是同一端点、挂同一服务；路径保留解析出的转义形式。

### 去重键（Key()）

| 实体 | 键 | 例 |
|---|---|---|
| 根域名 | 规范化域名（IDN 为 punycode） | `example.com`、`xn--fsqu00a.com` |
| 子域名 | 域名 `\|` 记录类型（原样参与，可为空） | `sub.example.com\|A`、`sub.example.com\|` |
| IP | 规范化地址 | `2001:db8::1` |
| 服务（HTTP） | 协议 `\|` 主机 `\|` 有效端口 | `https\|example.com\|443`、`http\|a.com\|8080` |
| 服务（其他） | 域名 `\|` IP `\|` 端口 `\|` 服务名（空字段留空段） | `example.com\|\|22\|ssh`、`\|10.0.0.1\|22\|ssh` |
| 应用 | 有包名时 `bundle:` + 包名，否则 `name:` + 应用名 | `bundle:com.example.app` |
| 端点 | 源（scheme://host[:非默认端口]）+ 模板化路径 `\|` 大写方法 | `https://api.example.com/users/{id}\|GET` |

路径模板化沿用参考源口径：纯数字段折叠为 `{id}`，UUID 为 `{uuid}`，16 位以上十六进制串为 `{hex}`，24 位以上字母数字段为 `{token}`；空路径按 `/`。端点键不含查询串，参数化的调用折叠到同一端点。

### 上级规则（Parent()）

- 根域名、IP：无上级（nil）。
- 子域名：上级是按公共后缀列表算出的根域名。名字本身是公共后缀（`com`、`localhost` 一类）或已经是注册域（`example.com`、`myserver.local` 一类）时不是子域名，构造报错——调用方选对构造函数，模型不猜。
- 服务：域名主机挂在子域名实体下，主机已是 apex、公共后缀或无法判定时挂在根域名实体下；IP 字面量主机挂在 IP 实体下。域名与 IP 同时给出时以域名侧为准。
- 应用：上级是构造时传入的服务（必填）。
- 端点：上级是 URL 源对应的 HTTP 服务，由程序算出。

### 已知限制

- 根域名构造不校验是否真的是 eTLD+1：传入 `www.example.com` 会原样成为根域名，与同名子域并存；调用方应传注册域。
- 子域名记录类型按原样参与键：`A` 与 `a` 是两个资产（参考源口径）。
- 非 ICANN 名按公共后缀表的缺省规则处理：整名是公共后缀的名字不能当子域名，`xxx.local` 一类按注册域处理。
- punycode 只实现编码方向（unicode → xn--）；纯 ASCII 名不经过编码器，`xn--…` 形式的合法性不做二次校验。
- 应用的上级链接是本仓契约（参考源的应用资产不挂服务）；类别、描述、ICP 等描述性字段不在模型里，归 store 的镜像条目。

## 查询语言（query）

解析与校验在本包，产出封闭的类型化语法树（`And`/`Or`/`Leaf`，经 `Node` 接口与 `Walk` 遍历）；执行在 store 包，这里不生成 SQL。空查询解析为 nil 树，含义是「不过滤」。

### 语法

- 子句：`字段=值`（模糊）、`字段==值`（精确）、`字段!=值`（排除）、数值六种比较（`> >= < <= == !=`）、裸词（跨主文本字段全文检索）、双引号字面量（可含空格与括号）。
- 组合：`AND`、`OR`（大小写不敏感）、括号分组；AND 优先于 OR；同一算符的链折叠成一个 n 元节点。
- 字段名不区分大小写；解析错误带位置（行:列，按字符计列）；校验错误（整数解析失败、算符与字段种类不配、枚举取值不认识）带子句位置。

### 字段表

只保留 store 能回答的字段——参考源专有而本仓没有对应属性的字段（`page_title`、`title`、`icp`、`app_icp`、`category`、`technology` 及别名、`status_code`、`status`、`task_id`、`company_id`）已删，它们落为裸词全文检索，不再是合法字段。

| 字段 | 种类 | 算符与取值 |
|---|---|---|
| `type` | 枚举 | 只支持 `==`/`!=`；取值为六个实体类型（引用 model 常量） |
| `coverage` | 枚举 | 只支持 `==`/`!=`；取值 `tested`、`untested`、`outside` |
| `project` | ID | 值必须是整数；算符不参与校验，执行一律按精确匹配 |
| `unit` | 字符串 | `=` 模糊、`==` 精确、`!=` 排除；按单位名匹配 |
| `port` | 数值 | 六种比较，值必须是整数 |
| `domain`、`root_domain`、`ip`、`url`、`service_type`、`method`、`path`、`app_name`、`bundle_id`、`record_type` | 字符串 | `=` 模糊、`==` 精确、`!=` 排除 |

模糊匹配在枚举字段上被拒绝而不是降级：`LIKE '%tested%'` 会把 untested 混进来，这类静默歧义宁可报错。字段在 store 的列与属性对应见「存储」一节。

### 已知限制

- 引号字面量没有转义：引号内不能再出现引号；未闭合的引号读到串尾，不报错（参考源口径）。
- 相邻裸词不是隐式 AND，是解析错误；组合必须显写 `AND`/`OR`。
- 模糊匹配没有转义层：值里的 `%` 与 `_` 按 SQL 通配符生效（参考源口径）。

## 存储（store）

SQLite 文件库，纯 Go 驱动 modernc.org/sqlite；只依赖标准库、该驱动与同仓 model、query。写操作走短事务，单写多读靠 SQLite 自身（WAL、busy_timeout）。

### 打开与版本

- `Open(path)`：文件不存在则新建并写入 schema；已存在则读 `PRAGMA user_version`，与 `SchemaVersion` 不符直接报错——不迁移、不清理、不动文件；版本相符但缺表同样拒绝。DSN 用 `net/url` 构造（`file:` + 转义后的路径 + pragma 查询串），路径里的空格、`?`、`#` 不会截断或改义。
- 连接参数在 DSN 里：`foreign_keys(1)`、`journal_mode(WAL)`、`busy_timeout(5000)`、`synchronous(NORMAL)`，每条池内连接生效。

### 表

- `assets`：一行一个实体。`(type, key)` 唯一（键来自 model），`label` 显示值，`parent_id` 上级（同键的上级是确定性计算，不可变），`unit_id` 归属单位（NULL = 未归属，见「单位」一节），`attrs` 类型相关属性（JSON），`first_seen`/`last_seen`（RFC3339 UTC；冲突更新时取较大者）。
- `units`：单位。`name` 归一化名唯一，`created_at` 建立时间；资产经 `unit_id` 外键挂靠。
三张带项目编号的表（`sources`、`members`、`candidates`）的 `project_id` 都是 TEXT，存外壳的项目编号原样（`p1` 这类字符串）——没有一个函数能把项目编号当数字传进去；「整库」用空串表达，不再有「零值项目」。

- `sources`：事实镜像。`(project_id, fact_id)` 唯一，`asset_id`、`assert_ver` 断言版本、`evidence` 证据引用列表（JSON 数组，调用方给什么存什么，读回空串按空列表）、`status` 有效/已撤回、`observed_at` 观察时间。
- `members`：项目范围。`(asset_id, project_id)` 主键，`via` 进入方式（`fact` 镜像 / `import` 导入 / `candidate` 候选登记）；同一资产可在多个项目。
- `candidates`：候选。`origin` 来源、`project_id`、`raw` 原始输入（JSON）、`status` 待评估/已评估/已登记/已放弃、评估结果（`priority`、`reason`、`enqueued`、`evaluator`、`evaluated_at`）、`review_hits` 待确认命中（JSON 数组，默认空；范围复核判定为 review 的行，操作员确认登记成功或放弃后清空）。
- `meta`：库级键值表。回填完成标记的落点——标记只在整次回填完成后写入，进程中途崩溃则下次启动重跑（Mirror 幂等）。

### 镜像与撤回

- `Mirror(input)`：调用方用 model 的构造函数建好实体（`MirrorInput.Entity`）再加来源（项目编号、事实 ID、断言版本）与证据引用列表（`MirrorInput.Evidence []string`，列存 JSON 数组，读回空串按空列表）；非 HTTP 服务、带记录的子域名等原来靠字符串形状表达不了的实体从此与主机镜像走同一入口。实体与上级链一起落库（上级不存在就建），写 sources（挂在实体自身），链上所有资产写入 members（`via=fact`）。nil 实体、零值实体（反射判定——零值子域名的 `Parent()` 会带出 typed-nil，链遍历会 panic，必须在入口拦下）、空项目编号、空事实 ID、非法断言版本都报错，整笔回滚。
- `Sources(assetID)`：读某资产的来源行（项目、事实 ID、断言版本、证据引用列表、状态、观察时间），详情页与项目视图用。
- `Exists(assetID)`：资产是否存在（详情接口 404 的依据）。
- `GetMeta/SetMeta`：meta 表读写。
- `Reset()`：一个事务清空全部表与标记，显式重建入口用；库是派生索引，账本不涉。
- `SetReviewHits(id, hits)` / `Drop(id)`：待确认命中的写入口（只在评估态）与放弃入口（登记前，命中一并清空）；`Register` 成功同样清空。
- `ClassifyRaw(raw, method)`：给只有裸字符串的调用方的分类函数（候选登记继续用它），规则不变：地址→IP；无路径的 URL→HTTP 服务；带路径的 URL→端点（方法缺省 GET）；其余→域名，真子域→子域名，否则根域名。
- 同一 `(project, fact)` 再次镜像：更新该来源的断言版本、证据、观察时间，指向本次镜像的资产，并把已撤回的来源复活为有效——新断言覆盖旧撤回。
- 归一化失败或校验失败（项目 ID、事实 ID、断言版本非法）返回错误，整笔回滚，不写一半。
- `WithdrawSource(projectID, factID)`：只把那条来源标成已撤回；资产、其他来源、membership 都不动。重复撤回幂等；来源不存在报错。

### 覆盖度

`Coverage(projectID)` 按项目算（项目编号必填，空串报错），返回三态计数与成员资产的状态列表——**只列本项目成员**，范围外资产只进 `Outside` 计数。「已测」的判定是一段共享 SQL（`testedSQL`），`Coverage()` 与查询的 `coverage` 字段都走它，只有一份真值来源：

- 资产本身有**本项目**的活跃来源；
- 或主机类资产（根域名、子域名、IP）的**直下服务**有本项目的活跃来源——服务挂在子域名下时，根域名不因它而 tested（根域名从不因子域被测而算已测）；
- 或端点、应用其所属服务已测。

全部来源都按 `project_id` 过滤：同一个资产在两个项目里是两个不同的判定。

### 候选

- 原始输入是 JSON 对象，形态约定（本仓约定，参考源无对应）：`{"raw": "…"}` 自动分类（同镜像）；`{"kind":"endpoint","raw":"…","method":"…"}` 显式端点；`{"kind":"service","domain":"…","ip":"…","port":N,"service_name":"…"}` 非 HTTP 服务；`{"kind":"subdomain","domain":"…","record_type":"…","record_value":[…]}` 带记录的子域名；`{"kind":"app","name":"…","bundle_id":"…","service":"URL"}` 挂在 HTTP 服务下的应用。形态在 `AddCandidate` 时就校验，不可能登记的候选不进池。
- `ListCandidates(projectID, status)`：按项目（必填）按状态（空为全部），按 id 升序。
- 哨兵错误（全部 `%w` 包装，调用方用 `errors.Is` 分派）：`ErrCandidateNotFound`——id 不在本项目（不存在或属于别的项目，两种刻意不可区分，调用方不能借错误差异探测别的项目）；`ErrCandidateNotEvaluated`——候选存在但还在 pending 上做登记；`ErrCandidateSettled`——候选已登记/已放弃，或并发下状态在 SELECT 与 UPDATE 之间被改走（n==0 路径同一哨兵）；`ErrStorage`——磁盘/数据库/事务的内部失败（`withTx` 的 Begin/Commit 与候选各写路径的语句失败都经它包装，原文与底层原因经双 `%w` 保留），与三个业务哨兵互不命中，调用方先判它再走业务分型（外壳答 500）。三个写操作（评估/登记/放弃）的 WHERE 都带 `project_id=?`，跨项目写不可达。
- `RecordEvaluation(projectID, id, priority, reason, enqueued, evaluator)`：待评估或已评估的候选可评估（重评估覆盖）；已登记、已放弃的拒绝（`ErrCandidateSettled`）。评估时间为写入时刻。
- `Register(projectID, id, admit)`：候选必须处于已评估（pending 上是 `ErrCandidateNotEvaluated`，已登记/已放弃上是 `ErrCandidateSettled`）。先归一化出实体与上级链，逐个（父先子后）调用调用方注入的 `admit` 复核；返回错误即整笔不落，候选留在已评估。`admit` 为 nil 时不复核（未配置范围的项目）。过审后链落库、写 members（`via=candidate`）、状态置已登记——同一个事务，状态原子切换，并发下重复登记报错。

### 查询执行

`Search(projectID, expr, opts)`：先解析并校验表达式，再翻译成参数化 SQL（占位符传值，不拼字符串）。`projectID` 非空（外壳的字符串编号）时限定该项目 members 里的资产，空串查整库。分页用游标（末位资产 id 的 base64，`Limit<=0` 时每页 50），按 id 升序稳定翻页；坏游标与语法/校验错误同类（`ErrInvalidQuery`，外壳 400 带原文）。返回值对象（`Asset`），不泄露 SQL 行。

字段对应表（执行器遇到没有对应的字段返回错误，不当成不匹配）：

| 查询字段 | store 对应 |
|---|---|
| `type` | `assets.type` 列 |
| `domain`、`root_domain`、`ip`、`port`、`url`、`service_type`、`method`、`path`、`app_name`、`bundle_id`、`record_type` | `json_extract(attrs, '$.…')`，键与 model 的字段一一对应 |
| `project` | 字符串项目编号（如 `p1`），空值在校验层拒绝；`members` 存在性（精确 `project_id`，算符不参与） |
| `unit` | `units` 表按名字匹配（`assets.unit_id IN (…)`） |
| `coverage` | `members` + `sources` 推导的三态；判定与 `Coverage()` 共用同一段 SQL；整库模式下 `project_id` 不过滤（任一项目） |

裸词检索 `label` 与 attrs 里的 domain、root_domain、url、ip、app_name、bundle_id。子域名的 `root_domain`、服务与端点的上级根域名在写入时冗余进 attrs，查询不用爬层级。

### 分组读取

`Roots()` 返回无上级资产（根域名与 IP），`Children(assetID)` 返回直接子级，按类型、显示值、id 排序，供界面分组折叠。

### 已知限制

- attrs 上的匹配走 `json_extract`，没有普通索引；当前量级（实例级库）可接受。
- `!=` 与 `NOT LIKE` 对 attrs 缺失（NULL）的行不命中：`method!=POST` 不会带出没有 method 属性的资产（三值逻辑，与参考源一致）。
- `coverage==outside` 在整库模式下恒为空：所有写入路径都会登记 membership。`coverage` 的 tested 判定与 `Coverage()` 共用同一段 SQL，两路结果不会分叉。
- `members.via='import'` 尚无写入方（表结构已支持，导入入口在外壳）。
- 分页按 id 升序，不按最近可见排序；界面排序自己排。
- candidates 的 JSON 形态是本仓约定；形态之外的字段被忽略，未知 kind 报错。

## 来源

逐包的移植来源文件写在包注释里；项目级的署名见仓库根目录的 `NOTICE`。
