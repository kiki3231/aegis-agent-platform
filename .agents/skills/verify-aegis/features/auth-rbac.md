# 登录与权限

## Sub-features

开发换票、匿名拒绝、只读角色访问和写入拒绝，会话所有权、认证主体优先及 ADMIN 运维权限。跨 Agent 绑定另由 Java 合同测试覆盖。

## How to get to it (user POV)

打开本轮 `urls.admin`，点击“登录控制台”。分别使用 admin、developer、viewer 登录，查看左侧角色信息及可用操作。

## Driving it with HTTP driver

```powershell
python scripts/verification/drive.py --state $state --feature auth_rbac --feature session_access
```

公开接口验证匿名列 Agent 为 401、viewer 可读且创建为 403、错误密码为 401。developer 无法取消、确认或继续 admin 的会话，自己的新会话成功且不受伪造 userId 影响。ADMIN 保留运维访问，未知 session 返回 404。只读数据库核对被拒绝的写入没有落库。

## Gotchas

这些账号只存在于本轮隔离开发配置。不得把开发换票当作生产 IdP 验证。跨用户会话操作必须返回拒绝并且没有调用 Engine，不能仅检查页面是否隐藏按钮。
