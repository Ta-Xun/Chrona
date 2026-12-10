# 第三方资源声明

Chrona 项目代码采用根目录 [MIT 许可证](LICENSE)。以下第三方资源和组件保留各自的版权与许可，项目的 MIT 授权不替代这些许可。

应用内嵌下列字体。字体分别适用随附的 SIL Open Font License 1.1，分发可执行文件时也应一并保留这些授权文本。

| 资源 | 作者及来源 | 随附授权 |
| --- | --- | --- |
| ZCOOL KuaiLe | Copyright 2018 The ZCOOL KuaiLe Project Authors，https://github.com/googlefonts/zcool-kuaile | `assets/fonts/ZCOOL-OFL.txt` |
| LXGW Marker Gothic | Copyright 2024 The LXGW Marker Gothic Project Authors，https://github.com/lxgw/LxgwMarkerGothic | `assets/fonts/MarkerGothic-OFL.txt` |
| Shantell Sans | Copyright 2022 The Shantell Sans Project Authors，https://github.com/arrowtype/shantell-sans | `assets/fonts/Shantell-OFL.txt` |

Shantell Sans 的 Bold / SemiBold 文件为可变字体的 700 / 600 字重静态实例。四份字体通过无损 gzip 打包，运行时加载至当前进程。压缩不会改变字形。

程序使用 Go 运行时、标准库以及 Windows 提供的系统 DLL。源码没有额外的第三方 Go 模块依赖。Go 组件的 BSD 风格许可随包保存在 [Go-LICENSE.txt](assets/licenses/Go-LICENSE.txt)。
