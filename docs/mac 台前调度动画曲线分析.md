# Mac 台前调度动画曲线分析

从一段 macOS 录屏里逐帧测出来的台前调度切换动画，供调整 `stage_mgr_go/internal/app/motion.go` 和 `flights.go` 时对照。

正文是结论和建议；附录依次是涉及的资料（A）、项目代码（B）、实测数据（C）和分析脚本（D）。

## 结论

1. **时间曲线是临界阻尼弹簧**：ω ≈ 16.2 rad/s，ζ = 1，从静止起步，没有回弹。
2. **窗口沿固定的弧线飞**：所有属性共用一个进度，弧线来自路径形状，不是 x、y 各用一套弹簧。
3. **到场和离场走同一条弧线**，方向相反：到场时先横移、后放大，离场时先缩小、后横移。
4. 本项目的时间曲线已经很接近，**主要差别是离场窗口的弧线**。

![左：进度随时间的变化；右：x 进度随缩放进度的变化](mac-台前调度动画曲线.png)

左图的点是 4 次切换的实测值（时间已按拟合结果校正抖动），黑线是拟合的弹簧，红色虚线是本项目现在的曲线（没有计入起飞前的等待和末尾的收尾修正）。右图蓝点是到场窗口，红点是离场窗口，虚线表示直线飞行。

## 时间曲线

```
q(t) = 1 − (1 + ωt)·e^(−ωt)        ω ≈ 16.2 ± 0.3 rad/s
```

| 写法 | 参数 |
| --- | --- |
| 本项目 | `spring(16.2, 1)` |
| 质量-刚度-阻尼 | mass 1，stiffness ≈ 263，damping ≈ 32.4 |
| SwiftUI | `.spring(response: 0.39, dampingFraction: 1)` |

速度在约 62ms 时最大，之后一路减速。

| 时间 | 17ms | 33ms | 50ms | 67ms | 100ms | 150ms | 200ms | 300ms | 400ms | 500ms |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 进度 | 3% | 10% | 20% | 30% | 48% | 70% | 83% | 95.5% | 98.9% | 99.7% |

### 和其他曲线比较

χ² / 自由度越小越吻合，1 左右或更小表示误差已经在测量噪声之内。

| 曲线 | χ² / 自由度 | 说明 |
| --- | --- | --- |
| 临界阻尼弹簧 | 0.57 | 只有一个参数 |
| 弹簧，ζ 不限 | 0.55 | ζ = 1.05 ± 0.05，与临界阻尼没有区别 |
| `cubic-bezier(.16, 1, .3, 1)`，610ms | 0.56 | 同样吻合，但要比弹簧晚约 35ms 开始 |
| CSS `ease`，458ms | 2.03 | 不合 |
| `easeOut` | 4.87 | 不合 |
| `easeInOut` | 7.33 | 不合 |

只看数据，分不出弹簧和那条贝塞尔，它们只在起步处不同。选弹簧是因为它参数最少，也能在中途打断时自然接上速度。

## 空间路径

下面用 σ 表示缩放进度，0 是侧边栏里的卡片，1 是舞台上的窗口。离场就是 σ 从 1 走到 0。

| 属性 | 卡片 | 舞台 | 变化方式 |
| --- | --- | --- | --- |
| 缩放 | 约 0.135 | 1 | 接近线性，中途最多比 q 慢约 4 个百分点 |
| 绕竖直轴的倾角 | 约 75° | 0° | 与 q 成线性 |
| 中心 y | 卡片槽位 | 窗口中心 | 基本跟着缩放走，略微领先 |
| 中心 x | 卡片槽位 | 窗口中心 | 缩放进度的二次曲线，见下 |

```
x(σ) = 1.88σ − 0.88σ²
```

这是控制点在 0.94 的二次贝塞尔。到场和离场分开拟合，控制点是 0.941 和 0.939，误差都在 0.8% 左右。

| σ | 0.10 | 0.25 | 0.50 | 0.75 | 0.90 |
| --- | --- | --- | --- | --- | --- |
| x 进度 | 0.18 | 0.42 | 0.72 | 0.92 | 0.98 |

- **透视**：整个屏幕共用一个相机，灭点在屏幕中心，透视距离约等于屏幕宽度。
- **先后**：到场和离场的窗口同时出发，到场的从一开始就画在上面。
- **收尾**：开始后约 0.55–0.6s，画面有一次很小的跳动，推测是飞行画面换成了真实窗口。

## 悬停

指针移到侧边栏卡片上时，**卡片只放大，不转动**。静止时的 3D 偏转在悬停时保持不变。

| | 静止 | 悬停 |
| --- | --- | --- |
| 宽 | 1 | 约 1.06–1.07 |
| 高（左边缘） | 1 | 约 1.06 |
| 右边缘与左边缘的高度比 | 约 0.90–0.92 | 约 0.94，与静止的差别在误差范围内 |

- 宽和高差不多同比例变大。如果卡片转正，宽度会比高度增加得多，录屏里没有这样。
- 放大过程约 0.2s，画面同时变亮一点。
- 切换开始前约 0.1s，卡片缩回原来的大小。
- 卡片只有约 100 像素宽，几度以内的转动量不出来。

本项目原来在悬停时把卡片从 24° 转到 6°，放大 4.5%。现在改成角度不变，放大 6.5%（`cardHoverLift`）。拖动卡片时仍会转向用户，因为录屏里没有拖动，无从对照。

## 与本项目对比

> 下面的建议已实现：窗口一律按固定路径飞，`ArcFlights` 开关已移除（`motion.go` 的 `arc`、`flights.go` 的 `flight.route`），中途打断也按这里的做法处理，有单测。本节的表格、建议和附录 B 描述的是修改之前的代码。

对照的是 `flightTime = 520ms`、飞行速度 1 倍时的参数，用时按 `glideAt` 的公式计算。

| | Mac | 本项目 |
| --- | --- | --- |
| 弹簧 | ω 16.2，ζ 1 | ω 14.4（`glideRate / flightTime`），ζ 1 |
| 起步 | 从静止开始 | 初速度 0.6（`glideLaunch`），之前等 40ms（`takeOffDelay`） |
| 到 50% | 104ms | 72ms，加上等待 112ms |
| 到 90% | 240ms | 215ms，加上等待 255ms |
| 到 99% | 410ms | 393ms，加上等待 433ms |
| 弧线 | 固定路径，来回重合 | `ArcFlights`：x、y 初速度不同（`arcAcross` 0.9、`arcDown` 0.2），来回都是 x 领先 |

### 建议

- **时间曲线不用改**。初速度补上了起飞前的等待，算上等待后，各点只比 Mac 晚 8–23ms。去掉初速度反而会更慢。
- **弧线改成固定路径**。`ArcFlights` 打开时，x 不再单独给初速度，而是由缩放进度算出来：

  ```
  x = x卡片 + (x舞台 − x卡片) · (1.88σ − 0.88σ²)
  ```

  离场时用同一个公式，σ 从 1 走到 0，就会先缩小、后横移。

- **中途打断要单独处理**。被打断的窗口不一定在新路径上，直接套公式会跳。可以把它与路径的偏差（位置和速度）当成另一个量，用同一根弹簧收到 0，再加到路径上。这个做法还没有验证。
- **倾角不用照搬**。75° 是 Mac 侧边栏卡片的静止角度，本项目的角度由设置决定；只要保持与进度成线性即可。灭点已照搬：所有卡片共用显示器竖直方向的中线（`layout.go` 的 `lean`），视距也随屏幕大小变化（`sight`），水平方向仍以卡片外侧边缘为准。

## 测量方法

- **素材**：1180×1080 的 H.264 录屏，30fps，共 154 帧，包含 4 次点击卡片的切换。
- **追踪**：用 SIFT 特征匹配求每帧窗口相对静止位置的单应矩阵，再按上面的透视相机分解成中心、缩放和倾角。
- **小卡片和被遮挡的窗口**：特征点不够，改用图像对齐。
- **拟合**：4 次切换共用一组弹簧参数，每次切换的开始时间单独估计，共 60 个采样点。录屏时间戳有约 8ms 的抖动，作为未知量一起估计。

## 局限

- 30fps 下，起步头 30ms 只有一帧左右，看不清细节。
- 测不出从点击到开始动的延迟。
- 离场窗口的中段被到场窗口挡住，那一段路径没有数据，只有两端的。
- 只测了一台机器、一种屏幕尺寸和左侧侧边栏，没有测中途打断、拖动卡片、多窗口组合和多显示器。

## 附录 A：涉及的资料

### 素材

- 录屏 `SnowShot_Video_2026-12-31_01-29-29.mp4`：只在本地，画面里有个人内容，不放进仓库。
- [对比图](mac-台前调度动画曲线.png)：由附录 D 的 `path.py` 生成。

### 参考文档

- [SwiftUI `spring(response:dampingFraction:blendDuration:)`](https://developer.apple.com/documentation/swiftui/animation/spring(response:dampingfraction:blendduration:))：`response = 2π / ω`，`dampingFraction` 就是 ζ。
- [Core Animation `CASpringAnimation`](https://developer.apple.com/documentation/quartzcore/caspringanimation)：`stiffness = ω²`，`damping = 2ζω`（mass 为 1）。
- [WWDC23：Animate with springs](https://developer.apple.com/videos/play/wwdc2023/10158/)
- [WWDC18：Designing Fluid Interfaces](https://developer.apple.com/videos/play/wwdc2018/803/)
- [easings.net：easeOutExpo](https://easings.net/#easeOutExpo)：即 `cubic-bezier(.16, 1, .3, 1)`，也是本项目的 `fadeEase`。
- [SciPy `least_squares`](https://docs.scipy.org/doc/scipy/reference/generated/scipy.optimize.least_squares.html)：拟合用的求解器。
- [MyGo](https://github.com/egoist/mygo)：本项目的界面框架，`ui.SpringOptions` 由它提供。

以上只是换算和背景资料。台前调度的参数全部来自实测，没有去查 Apple 是否公布过。

## 附录 B：涉及的项目代码

行号对应提交 `1418167`，路径都在 `stage_mgr_go/internal/` 下。

| 位置 | 内容 |
| --- | --- |
| `app/motion.go:42` `spring` | 由 ω、ζ 得到 MyGo 的弹簧动画 |
| `app/motion.go:64` `glideRate` | 飞行弹簧的 ω × 飞行时长 |
| `app/motion.go:70` `glideLaunch` | 从静止起飞时的初速度 |
| `app/motion.go:76` `arcAcross`、`arcDown` | 弧线模式下 x、y 的初速度，**改弧线从这里入手** |
| `app/motion.go:94` `glideAt` | 某一时刻的弹簧状态，含末尾修正 |
| `app/motion.go:128` `launch`、`:138` `arched` | 计算起飞速度，把它转成弧线 |
| `app/motion.go:146` `glide.pose`、`:156` `velocity` | 窗口此刻的位置和速度，**打断时靠它接上** |
| `app/flights.go:19` `flightTime` | 飞行时长 520ms；`:50` `flightSpan` 再除以速度设置 |
| `app/flights.go:28` `takeOffDelay`、`:29` `landingDelay` | 起飞和落地时与真实窗口重叠的时间 |
| `app/flights.go:286` `newTrip` | 给每个窗口定初速度；到场和离场都用同一个 `arched` |
| `app/flights.go:343` `flight.at`、`app/overview.go:168` | `glide.pose` 的两处调用，概览也在用 |
| `app/layout.go:43` `cardTilts`、`:34` `cardHoverLift` | 卡片的倾角和悬停时的放大倍数（这两处之后已按“悬停”一节改过） |
| `settings/settings.go:179` `ArcFlights` | 弧线飞行的开关 |
| `app/motion_test.go:17`、`:30`、`:43`、`:242`、`:260` | 起落点准确、不过冲、打断不跳、起步够快、弧线能落地；改曲线后要跑 |

现在的飞行曲线（摘自 `motion.go`，注释从略处见原文件）：

```go
const glideRate = 7.5
const glideLaunch = 0.6
const arcAcross, arcDown = 0.9, 0.2

func spring(omega, zeta float64) ui.Animation {
	return ui.Animation{Spring: ui.SpringOptions{Stiffness: omega * omega, Damping: 2 * zeta * omega}}
}

func glideAt(p float64, span time.Duration) glide {
	if p >= 1 || span <= 0 {
		return glide{}
	}
	w := glideRate / span.Seconds()
	t := max(p, 0) * span.Seconds()
	var g glide
	g.left, g.dLeft = springStep(1, 0, 1, w*w, 2*w, t)
	g.carry, g.dCarry = springStep(0, 1, 1, w*w, 2*w, t)
	g.launch = glideLaunch * w
	// The rest of the way at the end of the time, spread over it, none of
	// it at first: the speed it sets off at stays what it is.
	T := span.Seconds()
	restLeft, _ := springStep(1, 0, 1, w*w, 2*w, T)
	restCarry, _ := springStep(0, 1, 1, w*w, 2*w, T)
	k, dk := t*t/(T*T), 2*t/(T*T)
	g.left, g.dLeft = g.left-restLeft*k, g.dLeft-restLeft*dk
	g.carry, g.dCarry = g.carry-restCarry*k, g.dCarry-restCarry*dk
	return g
}

func launch(from, to pose, span time.Duration) pose {
	k := glideLaunch * glideRate / span.Seconds()
	return pose{
		x: (to.x - from.x) * k, y: (to.y - from.y) * k, w: (to.w - from.w) * k, h: (to.h - from.h) * k,
		tilt: (to.tilt - from.tilt) * float32(k),
	}
}

func arched(vel pose) pose {
	vel.x *= arcAcross / glideLaunch
	vel.y *= arcDown / glideLaunch
	return vel
}

func (g glide) pose(from, vel, to pose) pose {
	at := func(f, v, t float64) float64 { return t + (f-t)*g.left + v*g.carry }
	return pose{
		x: at(from.x, vel.x, to.x), y: at(from.y, vel.y, to.y),
		w: at(from.w, vel.w, to.w), h: at(from.h, vel.h, to.h),
		tilt: float32(at(float64(from.tilt), float64(vel.tilt), float64(to.tilt))),
	}
}
```

## 附录 C：实测数据

特征匹配直接测到的姿态，不含图像对齐得到的帧。单位是录屏像素；`pts` 是录屏时间戳（秒）；`in` 是到场，`out` 是离场。

切换 A 的参考帧与飞行画面略有出入，到场窗口的末段缩放约小 0.5%，所以拟合只用到第 44 帧。

弹簧拟合用了其中 60 行：全部到场数据，加上到场窗口太小而测不准的 5 帧所对应的离场数据。

<details>
<summary>展开数据（64 行）</summary>

```csv
switch,window,frame,pts,cx,cy,scale,tilt_deg
A,in,36,1.300,374.9,500.1,0.2851,55.1
A,in,37,1.333,501.3,517.3,0.3616,53.0
A,in,38,1.400,871.0,579.3,0.6949,24.5
A,in,39,1.433,939.5,600.0,0.8120,15.2
A,in,40,1.467,961.7,609.5,0.8640,11.0
A,in,41,1.500,977.9,618.9,0.9101,7.6
A,in,42,1.533,986.2,625.1,0.9463,4.5
A,in,43,1.567,990.9,629.6,0.9689,2.7
A,in,44,1.600,993.2,632.1,0.9815,1.6
A,out,36,1.300,1012.3,581.5,0.8125,15.2
A,out,37,1.333,944.7,566.5,0.7150,22.6
B,in,57,2.067,591.7,518.1,0.4034,48.6
B,in,58,2.100,929.2,563.8,0.6919,24.2
B,in,59,2.133,1015.7,582.6,0.8152,14.6
B,in,60,2.167,1043.2,590.6,0.8670,10.6
B,in,61,2.200,1064.2,598.5,0.9152,6.9
B,in,62,2.233,1075.8,603.7,0.9465,4.4
B,in,63,2.267,1083.9,608.1,0.9718,2.4
B,in,64,2.333,1086.4,609.7,0.9803,1.6
B,in,65,2.367,1089.1,611.5,0.9905,0.8
B,in,66,2.400,1090.2,612.2,0.9944,0.4
B,in,67,2.433,1090.8,612.5,0.9965,0.3
B,in,68,2.467,1091.1,612.9,0.9981,0.2
B,in,69,2.500,1091.3,613.0,0.9988,0.1
B,in,70,2.533,1090.7,613.0,0.9992,0.1
B,in,71,2.567,1091.2,613.1,0.9999,-0.1
B,out,55,2.000,984.2,622.0,0.9454,4.5
B,out,56,2.033,910.4,588.9,0.7650,18.7
B,out,57,2.067,844.8,572.1,0.6678,26.5
C,in,78,2.800,710.1,626.5,0.5217,38.1
C,in,79,2.833,843.2,623.2,0.6621,26.4
C,in,80,2.867,917.1,620.6,0.7725,17.9
C,in,81,2.900,955.1,618.8,0.8516,11.8
C,in,82,2.967,976.9,617.3,0.9152,6.9
C,in,83,3.000,986.5,616.4,0.9523,3.9
C,in,84,3.033,990.2,615.9,0.9702,2.5
C,in,85,3.067,992.3,615.6,0.9819,1.5
C,in,86,3.100,993.8,615.4,0.9910,0.7
C,in,87,3.133,994.4,615.3,0.9945,0.5
C,in,88,3.167,994.7,615.2,0.9966,0.3
C,in,89,3.233,994.8,615.2,0.9977,0.2
C,in,90,3.267,994.9,615.2,0.9985,0.1
C,in,91,3.300,994.2,615.2,0.9992,0.1
C,in,92,3.333,994.7,615.2,0.9995,0.0
C,out,76,2.733,1074.7,614.8,0.9448,4.6
C,out,77,2.767,980.8,619.4,0.7642,18.8
D,in,99,3.567,603.7,628.2,0.4135,48.0
D,in,100,3.600,826.9,623.8,0.5865,32.7
D,in,101,3.633,945.9,620.5,0.7151,22.3
D,in,102,3.667,1012.1,618.1,0.8112,15.0
D,in,103,3.733,1047.8,616.5,0.8781,9.9
D,in,104,3.767,1066.8,615.3,0.9224,6.4
D,in,105,3.800,1079.0,614.4,0.9565,3.7
D,in,106,3.833,1084.3,613.9,0.9737,2.3
D,in,107,3.867,1087.3,613.7,0.9836,1.4
D,in,108,3.900,1089.0,613.4,0.9899,0.9
D,in,109,3.933,1090.0,613.4,0.9937,0.5
D,in,110,3.967,1090.6,613.3,0.9962,0.4
D,in,111,4.000,1090.8,613.3,0.9972,0.3
D,in,112,4.033,1091.2,613.2,0.9985,0.1
D,in,113,4.067,1091.4,613.2,0.9991,0.1
D,in,114,4.100,1091.0,613.2,0.9994,0.1
D,out,98,3.533,975.4,617.4,0.9114,7.3
D,out,99,3.567,837.9,623.3,0.6582,27.0
```

</details>

## 附录 D：分析脚本

运行环境：Python 3.15、OpenCV 5.1.0、SciPy 1.18.1、NumPy、Matplotlib、ffmpeg。

脚本里的 `term`、`video`、`chat` 是录屏中的三个窗口。帧号、窗口尺寸和初值都是针对这段录屏写的，换一段录屏要先用 `diff.py`、`sheet.py`、`rect.py` 重新确定。

```bash
python3 -m venv venv && ./venv/bin/pip install numpy scipy opencv-python-headless matplotlib
mkdir -p frames
ffmpeg -i 录屏.mp4 -fps_mode passthrough frames/%03d.png
ffprobe -v error -select_streams v -show_entries frame=pts_time -of csv=p=0 录屏.mp4 | tr -d ',' > pts.txt

# 按顺序运行，后一步要用前一步的输出
for s in track cam full fit path; do ./venv/bin/python $s.py; done
```

<details>
<summary><code>diff.py</code>：相邻帧的画面差，用来找每次切换的起止帧</summary>

```python
import cv2,numpy as np
pts=[float(x) for x in open('pts.txt').read().split()]
p=None
for i,t in enumerate(pts):
    f=cv2.imread(f'frames/{i+1:03d}.png',0).astype(int)
    if p is not None:
        d=abs(f-p); print(f'{i+1}:{t:.3f}:{d.mean():.2f}',end='  ')
    p=f
```

</details>

<details>
<summary><code>sheet.py</code>：把一段帧拼成一张总览图，用来肉眼核对</summary>

```python
import cv2,numpy as np,sys
pts=[float(x) for x in open('pts.txt').read().split()]
a,b,cols,w,out=int(sys.argv[1]),int(sys.argv[2]),int(sys.argv[3]),int(sys.argv[4]),sys.argv[5]
ims=[]
for i in range(a,b+1):
    f=cv2.imread(f'frames/{i:03d}.png'); h=int(f.shape[0]*w/f.shape[1]); f=cv2.resize(f,(w,h),interpolation=cv2.INTER_AREA)
    cv2.putText(f,f'{i} {pts[i-1]:.3f}',(w-150,h-10),0,.6,(0,255,255),2); ims.append(f)
while len(ims)%cols: ims.append(np.zeros_like(ims[0]))
cv2.imwrite(out,np.vstack([np.hstack(ims[i:i+cols]) for i in range(0,len(ims),cols)]))
```

</details>

<details>
<summary><code>track.py</code>：SIFT + 单应矩阵，追踪每个窗口，输出 <code>track.json</code></summary>

```python
import cv2,numpy as np,json
pts=[float(x) for x in open('pts.txt').read().split()]
F=lambda i:cv2.imread(f'frames/{i:03d}.png',0)
sift=cv2.SIFT_create(12000,contrastThreshold=0.01)
# (name, reference frame, ref rect of window at rest, frames)
jobs=[('A_in_video',53,(150,130,1180,1075),range(35,54)),
      ('A_out_term',34,(245,60,1180,1075),range(34,53)),
      ('B_in_term',74,(245,60,1180,1075),range(54,75)),
      ('B_out_video',53,(150,130,1180,1075),range(53,75)),
      ('C_in_chat',95,(140,40,1180,1075),range(75,96)),
      ('C_out_term',74,(245,60,1180,1075),range(74,96)),
      ('D_in_term',119,(245,60,1180,1075),range(97,120)),
      ('D_out_chat',96,(140,40,1180,1075),range(96,120))]
res={}
for name,ref,(x0,y0,x1,y1),fr in jobs:
    R=F(ref); m=np.zeros_like(R); m[y0:y1,x0:x1]=255
    # multi-scale refs so that small cards match too
    refs=[]
    for s in (1,.6,.35,.2):
        r=cv2.resize(R,None,fx=s,fy=s,interpolation=cv2.INTER_AREA); mm=cv2.resize(m,(r.shape[1],r.shape[0]),interpolation=cv2.INTER_NEAREST)
        k,d=sift.detectAndCompute(r,mm); refs.append((np.array([q.pt for q in k])/s,d))
    P=np.vstack([a for a,_ in refs]); D=np.vstack([d for _,d in refs])
    out=[]
    for i in fr:
        g=F(i); up=2; g2=cv2.resize(g,None,fx=up,fy=up,interpolation=cv2.INTER_CUBIC)
        k,d=sift.detectAndCompute(g2,None); Q=np.array([q.pt for q in k])/up
        mt=cv2.BFMatcher().knnMatch(d,D,k=2)
        good=[a for a,b in mt if a.distance<.8*b.distance or np.hypot(*(P[a.trainIdx]-P[b.trainIdx]))<4]
        if len(good)<12: out.append((i,None)); continue
        a=np.float32([P[q.trainIdx] for q in good]); b=np.float32([Q[q.queryIdx] for q in good])
        H,inl=cv2.findHomography(a,b,cv2.USAC_MAGSAC,1.5,maxIters=20000,confidence=.9999)
        n=int(inl.sum()) if inl is not None else 0
        out.append((i,H.tolist() if H is not None and n>=12 else None,n))
        if H is None: continue
        def q(x,y):
            v=H@[x,y,1]; return v[:2]/v[2]
        L0,L1=q(x0,y0),q(x0,y1); M0,M1=q(x0+800,y0),q(x0+800,y1)
        hl=np.hypot(*(L1-L0))/(y1-y0); hr=np.hypot(*(M1-M0))/(y1-y0)
        print(f'{name} {i} t={pts[i-1]:.3f} n={n:4d} L=({(L0+L1)[0]/2:7.1f},{(L0+L1)[1]/2:7.1f}) hl={hl:.4f} hr={hr:.4f} w={(M0-L0)[0]/800:.4f}')
    res[name]=out
json.dump(res,open('track.json','w'))
```

</details>

<details>
<summary><code>rect.py</code>：把飞行中的窗口还原成正视图，用来读出窗口的完整尺寸（<code>pose.py</code> 里的 <code>RECT</code>）</summary>

```python
import cv2,numpy as np,json
T=json.load(open('track.json'))
def H(n,i):
    return np.array([r for r in T[n] if r[0]==i][0][1])
rows=[]
for n,i in (('B_in_term',57),('D_in_term',99),('A_in_video',37),('A_in_video',38),('C_in_chat',78)):
    f=cv2.imread(f'frames/{i:03d}.png')
    S=np.diag([.3,.3,1.])
    # rest -> warped canvas (2600x1500 at .3)
    w=cv2.warpPerspective(f,S@np.linalg.inv(H(n,i)),(780,480))
    for x in range(0,2600,200): cv2.line(w,(int(x*.3),0),(int(x*.3),8 if x%1000 else 20),(0,255,255),1)
    for y in range(0,1600,200): cv2.line(w,(0,int(y*.3)),(8 if y%1000 else 20,int(y*.3)),(0,255,255),1)
    cv2.putText(w,f'{n} {i}',(300,470),0,.6,(0,255,255),1); rows.append(w)
rows.append(np.zeros_like(rows[0]))
cv2.imwrite('rect.png',np.vstack([np.hstack(rows[k:k+2]) for k in (0,2,4)]))
```

</details>

<details>
<summary><code>pose.py</code>：把单应矩阵分解成中心、缩放和透视量</summary>

```python
import numpy as np,json
from scipy.optimize import least_squares
pts=[float(x) for x in open('pts.txt').read().split()]
T=json.load(open('track.json'))
RECT={'term':(240,33,1943,1193),'video':(143,130,1847,1137),'chat':(140,33,1850,1197)}
def local(H,W):
    x0,y0,x1,y1=RECT[W]; c=np.array([(x0+x1)/2,(y0+y1)/2])
    q=lambda x,y:(lambda v:v[:2]/v[2])(H@[x,y,1.])
    p=q(*c); e=1.
    sx=(q(c[0]+e,c[1])-q(c[0]-e,c[1]))/2; sy=(q(c[0],c[1]+e)-q(c[0],c[1]-e))/2
    w=H@[c[0],c[1],1.]; k=H[2,0]/w[2]; ky=H[2,1]/w[2]
    return p,sx,sy,k,ky
if __name__=='__main__':
    for n in T:
        W=n.split('_')[-1]
        for r in T[n]:
            if r[1] is None or r[2]<100: continue
            p,sx,sy,k,ky=local(np.array(r[1]),W); s=sy[1]; c=sx[0]/s
            th=np.degrees(np.arccos(min(1,c)))
            d=s*np.sin(np.radians(th))/k if abs(k)>1e-6 else 0
            print(f'{n:13s}{r[0]} {pts[r[0]-1]:.3f} c=({p[0]:7.1f},{p[1]:6.1f}) s={s:.4f} sx/sy={c:.4f} th={th:5.1f} skew=({sx[1]/s:.4f},{sy[0]/s:.4f}) k={k*1e4:.3f} k/s={k/s*1e4:.3f} ky={ky*1e4:.3f} d={d:.0f}')
```

</details>

<details>
<summary><code>cam.py</code>：拟合全屏共用的透视相机，输出 <code>cam.json</code></summary>

```python
import numpy as np,json
from scipy.optimize import least_squares
from pose import *
rows=[]
for n in T:
    if n.startswith('A_in'): continue   # its reference frame is the real window, slightly different content
    for r in T[n]:
        if r[1] is None or r[2]<150: continue
        p,sx,sy,k,ky=local(np.array(r[1]),n.split('_')[-1]); s=sy[1]
        if s>.97: continue
        rows.append((n,r[0],p[0],p[1],s,k/s,sx[0]/s,sx[1]/s))
A=np.array([r[2:] for r in rows]); cx,cy,s,m,c,sl=A.T
f=lambda q:np.r_[np.sqrt(np.clip(1-(m*q[0]*1000)**2,1e-6,1))-(cx-q[1]*1000)*m-c, -(cy-q[2]*1000)*m-sl]
r=least_squares(f,[1.6,1.0,.62],loss='soft_l1',f_scale=.002); print('d,xv,yv',r.x*1000,'rms',np.sqrt(np.mean(f(r.x)**2)))
d,xv,yv=r.x*1000
for q,res in zip(rows,f(r.x)): print(q[0],q[1],'cx %.0f s %.3f theta %.1f  res %.4f'%(q[2],q[4],np.degrees(np.arcsin(min(1,q[5]*d))),res))
json.dump([d,xv,yv],open('cam.json','w'))
```

</details>

<details>
<summary><code>photo.py</code>：对特征点不够的小卡片和被遮挡窗口做图像对齐</summary>

```python
import cv2,numpy as np,json
from scipy.optimize import least_squares
from pose import *
d,xv,yv=json.load(open('cam.json'))
G=lambda i:cv2.imread(f'frames/{i:03d}.png').astype(np.float32)
src={}
for W,(n,i) in {'term':('D_in_term',99),'video':('A_in_video',37),'chat':('C_in_chat',78)}.items():
    x0,y0,x1,y1=RECT[W]; H=np.array([r for r in T[n] if r[0]==i][0][1]); q=.4
    S=np.array([[1/q,0,x0],[0,1/q,y0],[0,0,1.]])
    src[W]=cv2.warpPerspective(G(i),np.linalg.inv(np.linalg.inv(S)@np.linalg.inv(H)@np.eye(3)) ,(int((x1-x0)*q),int((y1-y0)*q)),flags=cv2.INTER_LINEAR|cv2.WARP_INVERSE_MAP)
def th_of(s): return np.radians(np.interp(s,[.135,.4135,.5865,.7151,.8112,.8781,.9224,.9565,1],[75,48,32.7,22.3,15,9.9,6.4,3.7,0]))
def Hof(W,cx,cy,s,th):
    # screen homography from local (u,v) centred plane
    st,ct=np.sin(th),np.cos(th)
    X,Y=cx-xv,cy-yv
    P=np.array([[s*ct,0,X],[0,s,Y],[s*st/d,0,1.]])
    return np.array([[1,0,xv],[0,1,yv],[0,0,1.]])@P
def cover(W,p,shape,grow=0):
    x0,y0,x1,y1=RECT[W]; w,h=(x1-x0)/2+grow,(y1-y0)/2+grow
    c=cv2.perspectiveTransform(np.float64([[[-w,-h],[w,-h],[w,h],[-w,h]]]),Hof(W,*p))[0]
    m=np.zeros(shape,np.uint8); cv2.fillConvexPoly(m,np.round(c).astype(np.int32),255); return m
def align(W,i,p0,front=None,lim=None,tie=False):
    f=cv2.GaussianBlur(G(i),(0,0),1.0); x0,y0,x1,y1=RECT[W]; q=.4
    vis=np.full(f.shape[:2],255,np.uint8); vis[:12]=0
    if front: vis[cover(front[0],front[1],vis.shape,30)>0]=0
    m=cover(W,p0,vis.shape,-20)&vis
    if (m>0).sum()<300: return None
    ys,xs=np.nonzero(m); 
    if len(xs)>30000: k=np.random.default_rng(0).choice(len(xs),30000,False); ys,xs=ys[k],xs[k]
    tgt=f[ys,xs]
    A=np.array([[q,0,(x1-x0)*q/2],[0,q,(y1-y0)*q/2],[0,0,1]])
    def warp(p):
        s=p[2]
        sb=cv2.GaussianBlur(src[W],(0,0),max(q/s*.6+ (q/s)*.8,.3)) if q/s>.5 else src[W]
        M=A@np.linalg.inv(Hof(W,*p)); v=M@np.vstack([xs,ys,np.ones(len(xs))]); u=v[:2]/v[2]
        return cv2.remap(sb,u[0].astype(np.float32).reshape(-1,1),u[1].astype(np.float32).reshape(-1,1),cv2.INTER_LINEAR,borderMode=cv2.BORDER_REPLICATE)[:,0]
    sc=np.array([10,10,.02,.05])
    def res(z):
        p=np.array(p0)+z*sc
        if tie: p[3]=th_of(p[2])
        w=warp(p)
        a,b=w.ravel(),tgt.ravel(); am,bm=a.mean(),b.mean(); g=((a-am)*(b-bm)).sum()/max(((a-am)**2).sum(),1e-6)
        return ((a-am)*g-(b-bm))/max(b.std(),1)
    best=None
    for dx in (0,-1.2,1.2):
        for ds in (0,-.6,.6):
            r=least_squares(res,[dx,0,ds,0],loss='soft_l1',f_scale=.3,diff_step=.02,max_nfev=40)
            if best is None or r.cost<best.cost: best=r
    p=np.array(p0)+best.x*sc
    if tie: p[3]=th_of(p[2])
    w=warp(p); cc=np.corrcoef(w.ravel(),tgt.ravel())[0,1]
    return p,cc,len(xs)
if __name__=='__main__':
    # rest cards; initial guess from contact sheets
    for W,i,g in (('video',35,(92,457,.148,1.0)),('video',74,(92,457,.148,1.0)),('video',119,(92,457,.148,1.)),
                  ('term',53,(80,460,.13,1.0)),('term',54,(80,460,.13,1.)),('term',95,(80,640,.13,1.)),('term',97,(80,640,.13,1.)),
                  ('chat',74,(85,640,.13,1.)),('chat',75,(85,640,.13,1.)),('chat',119,(85,640,.13,1.))):
        p,cc,n=align(W,i,g); p,cc,n=align(W,i,p)
        print(W,i,'cx %.1f cy %.1f s %.4f th %.1f'%(p[0],p[1],p[2],np.degrees(p[3])),'cc %.4f n %d'%(cc,n))
        f=cv2.imread(f'frames/{i:03d}.png'); x0,y0,x1,y1=RECT[W]; w,h=(x1-x0)/2,(y1-y0)/2
        c=cv2.perspectiveTransform(np.float64([[[-w,-h],[w,-h],[w,h],[-w,h]]]),Hof(W,*p))[0]
        cv2.polylines(f,[np.round(c*8).astype(np.int32)],True,(0,255,255),1,cv2.LINE_AA,3)
        cv2.imwrite(f'card_{W}_{i}.png',cv2.resize(f[340:760,0:230],None,fx=2,fy=2))
    ims=[cv2.imread(f'card_{a}.png') for a in ('video_35','term_54','chat_75','term_97','video_119')]
    cv2.imwrite('cards.png',np.hstack(ims))
```

</details>

<details>
<summary><code>full.py</code>：汇总所有窗口每一帧的姿态，输出 <code>poses.json</code></summary>

```python
import numpy as np,json
from photo import *
P={}
def sift(n,i):
    r=[r for r in T[n] if r[0]==i]
    if not r or r[0][1] is None or r[0][2]<150: return None
    W=n.split('_')[-1]; p,sx,sy,k,ky=local(np.array(r[0][1]),W); s=sy[1]
    return [p[0],p[1],s,float(np.arcsin(np.clip(k/s*d,-1,1)))]
jobs=[('A_in_video','A_out_term',35,53,461),('B_in_term','B_out_video',54,74,461),('C_in_chat','C_out_term',75,95,637),('D_in_term','D_out_chat',97,118,637)]
for a,b,i0,i1,cy in jobs:
    wa,wb=a.split('_')[-1],b.split('_')[-1]
    for i in range(i0,i1+1):
        p=sift(a,i)
        if p is None:   # small card: photometric from rest or previous
            q=align(wa,i,P.get((a,i-1),[98.5,cy,.137,1.309])[:4]); 
            if q: q2=align(wa,i,q[0]); q=q2 or q; p=list(q[0])+[q[1]]
        if p: P[a,i]=p
    # out: forward SIFT, then backward photometric from the rest card
    for i in range(i0,i1+1):
        p=sift(b,i)
        if p: P[b,i]=p
        elif i>i0+4: break
    last=[98.5,cy,.137,1.309]
    for i in range(i1,i0,-1):
        if (b,i) in P: break
        q=align(wb,i,last,front=(wa,P[a,i][:4]),tie=True)
        if q is None: print('lost',b,i); break
        P[b,i]=list(q[0])+[q[1]]; last=list(q[0])
        if q[1]<.5: print('weak',b,i,q[1])
    for n in (a,b):
        for i in range(i0,i1+1):
            if (n,i) in P:
                p=P[n,i]; print(f'{n:13s}{i} {pts[i-1]:.3f} cx {p[0]:7.1f} cy {p[1]:6.1f} s {p[2]:.4f} th {np.degrees(p[3]):5.1f}', '' if len(p)<5 else 'cc %.3f'%p[4])
json.dump([[k[0],k[1],*map(float,v[:4]),float(v[4]) if len(v)>4 else 1.] for k,v in P.items()],open('poses.json','w'))
```

</details>

<details>
<summary><code>fit.py</code>：拟合弹簧和贝塞尔曲线，得到 ω、ζ 和对比表</summary>

```python
import numpy as np,json
from scipy.optimize import least_squares,brentq
pts=[float(x) for x in open('pts.txt').read().split()]
P={(a,b):v for a,b,*v in json.load(open('poses.json'))}
S0,TH=.1355,np.radians(75)
sw={'A':(35,range(36,45)),'B':(54,range(55,72)),'C':(75,range(76,93)),'D':(97,range(98,115))}
IN={'A':'A_in_video','B':'B_in_term','C':'C_in_chat','D':'D_in_term'};OUT={'A':'A_out_term','B':'B_out_video','C':'C_out_term','D':'D_out_chat'}
bad={('B',55),('B',56),('C',76),('C',77),('D',98)}
data=[]
for k,(i0,fr) in sw.items():
    for i in fr:
        v=P.get((IN[k],i)); q=None
        if v and (k,i) not in bad: q=1-v[3]/TH if v[2]<.97 else 1-(1-v[2])/(1-S0)
        else:
            o=P.get((OUT[k],i))
            if o and o[2]>.6: q=o[3]/TH
        if q is not None: data.append((k,i,pts[i-1],q))
K=[a[0] for a in data]; t=np.array([a[2] for a in data]); q=np.array([a[3] for a in data]); idx=np.array(['ABCD'.index(k) for k in K])
start=np.array([pts[sw[k][0]-1] for k in 'ABCD'])
def spring(tt,w,z,v=0.):
    tt=np.maximum(tt,0)
    if abs(z-1)<1e-4: return 1-np.exp(-w*tt)*(1+(w-v)*tt)
    if z<1:
        wd=w*np.sqrt(1-z*z); return 1-np.exp(-z*w*tt)*(np.cos(wd*tt)+(z*w-v)/wd*np.sin(wd*tt))
    r=w*np.sqrt(z*z-1); a,b=-z*w+r,-z*w-r; A=(-b-v)/(a-b); return 1-(A*np.exp(a*tt)+(1-A)*np.exp(b*tt))
def bez(tt,x1,y1,x2,y2,T):
    u=np.clip(tt/T,0,1); lo=np.zeros_like(u); hi=np.ones_like(u)
    for _ in range(40):
        m=(lo+hi)/2; x=3*m*(1-m)**2*x1+3*m*m*(1-m)*x2+m**3; lo=np.where(x<u,m,lo); hi=np.where(x<u,hi,m)
    m=(lo+hi)/2; return 3*m*(1-m)**2*y1+3*m*m*(1-m)*y2+m**3
sj=.012  # how far a frame's timestamp may be off, in seconds
sig=lambda q:.003+.02*np.abs(1-q)
def run(f,p0,name,jit=True,lo=None,hi=None):
    n=len(p0)
    def res(z):
        p=z[:n]; t0=start+z[n:n+4]; tt=t-t0[idx]
        if jit: tt=tt+z[n+4:]*sj
        r=(f(tt,*p)-q)/sig(q); return np.r_[r,z[n+4:]] if jit else r
    z0=np.r_[p0,np.full(4,.01),np.zeros(len(t) if jit else 0)]
    L=np.r_[lo if lo is not None else np.full(n,-np.inf),np.full(4,-.06),np.full(len(z0)-n-4,-4)]; U=np.r_[hi if hi is not None else np.full(n,np.inf),np.full(4,.06),np.full(len(z0)-n-4,4)]
    r=least_squares(res,z0,bounds=(L,U),x_scale='jac',max_nfev=3000); J=r.jac
    cov=np.linalg.pinv(J.T@J); chi=2*r.cost; m=len(t)
    e=np.sqrt(np.diag(cov))[:n]*np.sqrt(max(chi/max(m-n-4,1),1))
    tt=t-(start+r.x[n:n+4])[idx]; rm=np.sqrt(np.mean((f(tt,*r.x[:n])-q)**2))
    print(f'{name:34s} chi2/dof {chi/(m-n-4):7.2f} rms_raw {rm:.4f}  p',np.round(r.x[:n],3),'±',np.round(e,3),'t0 ms',np.round(r.x[n:n+4]*1000,0),('jit rms %.0f ms'%(np.std(r.x[n+4:])*sj*1000) if jit else ''))
    return r
if __name__=='__main__':
    print(len(t),'samples')
    for j in (True,False):
        print('--- jitter',j)
        run(lambda x,w:spring(x,w,1.),[16.],'critically damped',j,[2],[80])
        run(lambda x,w,z:spring(x,w,z),[16.,.95],'spring w,zeta',j,[2,.3],[80,3])
        run(lambda x,w,v:spring(x,w,1.,v),[16.,1.],'critical + v0',j,[2,-5],[80,60])
        run(lambda x,T:bez(x,.25,.1,.25,1,T),[.5],'CSS ease (CA default)',j,[.1],[2])
        run(lambda x,T:bez(x,.42,0,.58,1,T),[.5],'easeInEaseOut',j,[.1],[2])
        run(lambda x,T:bez(x,0,0,.58,1,T),[.5],'easeOut',j,[.1],[2])
        run(lambda x,T:bez(x,.16,1,.3,1,T),[.7],'easeOutExpo-like (.16,1,.3,1)',j,[.1],[3])
        run(lambda x,a,b,c,e,T:bez(x,a,b,c,e,T),[.25,.1,.25,1,.6],'free bezier',j,[0,0,0,0,.2],[1,1.5,1,1.5,1.5])
    print('per switch, w and zeta')
    ta,qa,ia=t.copy(),q.copy(),idx.copy()
    for k in range(4):
        s=ia==k; t,q,idx=ta[s],qa[s],ia[s]
        run(lambda x,w:spring(x,w,1.),[16.],'ABCD'[k]+' critical',True,[2],[80])
        run(lambda x,w,z:spring(x,w,z),[16.,.95],'ABCD'[k]+' w,zeta',True,[2,.3],[80,3])
```

</details>

<details>
<summary><code>path.py</code>：拟合弧线路径，画出本文的对比图</summary>

```python
import numpy as np,json
from fit import *
import matplotlib; matplotlib.use('Agg'); import matplotlib.pyplot as plt
C={'term':(1091.6,613.2),'video':(995.1,633.6),'chat':(995.1,615.1)}
def rows(names,ok):
    o=[]
    for (n,i),v in P.items():
        if n in names and ok(n,i,v):
            W=n.split('_')[-1]; cy=461 if n[0] in 'AB' else 636.7
            o.append((n,i,1-v[3]/TH,(v[0]-98.5)/(C[W][0]-98.5),(v[1]-cy)/(C[W][1]-cy),(v[2]-S0)/(1-S0)))
    return o
good=lambda n,i,v:(v[4]==1. or (n[0]=='B' and i>=59 and v[4]>.7)) and .14<v[2]<.985 and (n[0],i) not in bad
i_=rows(IN.values(),good); o_=rows(OUT.values(),good)
from scipy.optimize import minimize_scalar
for nm,r in (('in',i_),('out',o_)):
    s=np.array([a[5] for a in r]); x=np.array([a[3] for a in r]); y=np.array([a[4] for a in r])
    g=lambda c:np.sum((2*s*(1-s)*c+s*s-x)**2); m=minimize_scalar(g,bounds=(.3,1.2),method='bounded'); print(nm,'n',len(r),'x(s) quadratic control',round(m.x,3),'rms',round(np.sqrt(m.fun/len(r)),4))
    for a in sorted(r,key=lambda a:a[5]): print('  %s %d scale %.3f x %.3f y %.3f'%(a[0],a[1],a[5],a[3],a[4]))
w=16.2
for v in (.5,.9,.95,.99): print('q',v,'t ms',round(1000*brentq(lambda T:float(spring(np.array(T),w,1.))-v,0,2)))
print('peak speed',w/np.e,'at ms',1000/w)
r=run(lambda x,w:spring(x,w,1.),[16.],'crit',True,[2],[80])
t0=start+r.x[1:5]; tt=t+r.x[5:]*sj-t0[idx]
g=np.linspace(0,.7,300); fig,ax=plt.subplots(1,2,figsize=(13,5))
for k in range(4): ax[0].plot(tt[idx==k]*1000,q[idx==k],'o',ms=5,label='switch '+'ABCD'[k])
ax[0].plot(g*1000,spring(g,r.x[0],1.),'k',label=f'critically damped, w={r.x[0]:.1f} rad/s')
W=14.4; lv=.6*W; ax[0].plot(g*1000,spring(g,W,1.,lv),'r--',lw=1,label='project now (glide, launch 0.6, untrimmed)')
ax[0].set_xlabel('ms'); ax[0].set_ylabel('progress'); ax[0].legend(); ax[0].grid(alpha=.3)
for r_,c,l in ((i_,'C0','arriving'),(o_,'C3','departing')): ax[1].plot([a[5] for a in r_],[a[3] for a in r_],'o',color=c,label=l+' x')
ax[1].plot([0,1],[0,1],'k:'); ax[1].set_xlabel('scale progress (0 = card, 1 = stage)'); ax[1].set_ylabel('x progress'); ax[1].legend(); ax[1].grid(alpha=.3)
plt.tight_layout(); plt.savefig('result.png',dpi=90)
```

</details>

<details>
<summary><code>hover.py</code>：量悬停时卡片的宽、高和左右边缘的比例；只用到 <code>frames</code> 和 <code>pts.txt</code>，单独运行</summary>

```python
import cv2,numpy as np,sys
pts=[float(x) for x in open('pts.txt').read().split()]
K=5; s=cv2.SIFT_create(6000,contrastThreshold=.004)
def im(i):
    f=cv2.imread(f'frames/{i:03d}.png',0)[340:760,0:230]; return cv2.resize(f,None,fx=K,fy=K,interpolation=cv2.INTER_CUBIC)
# card corners at rest in full-frame px: read from the 3x picture (origin y=350)
Q={'top':np.float32([[12,371],[114.5,385],[114.5,472],[12,466]]),'mid':np.float32([[12,487],[114,492],[114,590],[12,596]])}
def run(nm,ref,fr):
    q=Q[nm]; c=q.mean(0); inner=(q-c)*.93+c
    g=im(ref); m=np.zeros_like(g); cv2.fillConvexPoly(m,np.int32((inner-[0,340])*K),255)
    if nm=='top': cv2.rectangle(m,(0,int((444-340)*K)),(int(32*K),int(475*K)),0,-1)
    else: cv2.rectangle(m,(0,int((574-340)*K)),(int(32*K),int(605*K)),0,-1)
    a,da=s.detectAndCompute(g,m)
    for i in fr:
        b,db=s.detectAndCompute(im(i),None)
        mt=[p for p,r in cv2.BFMatcher().knnMatch(da,db,k=2) if p.distance<.8*r.distance]
        A=np.float32([a[p.queryIdx].pt for p in mt])/K+[0,340]; B=np.float32([b[p.trainIdx].pt for p in mt])/K+[0,340]
        ok=np.hypot(*(A-B).T)<12; A,B=A[ok],B[ok]
        if len(A)<20: print(nm,i,'few',len(A)); continue
        H,inl=cv2.findHomography(A,B,cv2.USAC_MAGSAC,.5,maxIters=20000,confidence=.9999); n=int(inl.sum())
        p=cv2.perspectiveTransform(q[None].astype(np.float64),H)[0]; hl=p[3,1]-p[0,1]; hr=p[2,1]-p[1,1]; w=(p[1,0]-p[0,0]+p[2,0]-p[3,0])/2
        h0l,h0r,w0=q[3,1]-q[0,1],q[2,1]-q[1,1],q[1,0]-q[0,0]
        print(f'{nm} {i:3d} {pts[i-1]:.3f} n={n:4d}/{len(A)} width x{w/w0:.4f} leftH x{hl/h0l:.4f} rightH x{hr/h0r:.4f} taper {hr/hl:.4f} (rest {h0r/h0l:.4f}) leftX {p[0,0]-q[0,0]:+.2f} ctr {(p.mean(0)-c).round(2)}')
run('top',2,list(range(14,36))); run('mid',2,range(5,36))
```

</details>
