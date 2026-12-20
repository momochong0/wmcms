// wmcms 是内容管理系统的可执行入口。
// 自定义进程（queue / schedule）通过匿名导入 processes 完成注册；
// 应用命令通过根包 wmcms 导入 commands 完成注册。
package main

import (
	"github.com/momochong0/wmcms"
	"github.com/momochong0/wmcms/bootstrap"
	_ "github.com/momochong0/wmcms/processes"
)

func main() {
	wmcms.Run(bootstrap.Options())
}
