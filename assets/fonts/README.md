# Chrona的离线字体

- `ZCOOLKuaiLe-Regular.ttf` 用于标题、索引标签与按钮。[字体来源](https://github.com/google/fonts/tree/main/ofl/zcoolkuaile) · [授权](ZCOOL-OFL.txt)
- `LXGWMarkerGothic-Regular.ttf` 用于正文、输入框与图表提示。[字体来源](https://github.com/google/fonts/tree/main/ofl/lxgwmarkergothic) · [授权](MarkerGothic-OFL.txt)
- `ShantellSans-Bold.ttf` 与 `ShantellSans-SemiBold.ttf` 分别用于汇总数字与时间列，由原始可变字体生成 700、600 字重的静态实例。[字体来源](https://github.com/google/fonts/tree/main/ofl/shantellsans) · [授权](Shantell-OFL.txt)

仓库保存上述四个文件的 `.ttf.gz` 无损压缩版，构建时直接内嵌到程序，不再同时保存重复的未压缩副本。可用 gzip 工具还原。主窗口首次打开时，也会扫描程序目录及其上级的 `assets/fonts/` 中额外放入的 `.ttf` 与 `.otf`。字体仅注册至当前进程，单独分发可执行文件时仍可离线加载。系统回退为幼圆、微软雅黑 UI 与 Comic Sans MS。
