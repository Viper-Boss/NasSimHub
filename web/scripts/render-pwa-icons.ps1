# Draw the NasSimHub launcher mark without a network or a font dependency.
using namespace System.Drawing
using namespace System.Drawing.Drawing2D
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing

$box = [Rectangle]::new(0, 0, 512, 512)
$ink = [ColorTranslator]::FromHtml('#091728')
$sky = [LinearGradientBrush]::new($box, [ColorTranslator]::FromHtml('#183961'), $ink, 58.0)
$cat = [LinearGradientBrush]::new($box, [ColorTranslator]::FromHtml('#a7fff4'), [ColorTranslator]::FromHtml('#3093ff'), 75.0)
$signal = [Pen]::new([ColorTranslator]::FromHtml('#7df4f6'), 20)
$face = [Pen]::new($ink, 21)
$signal.StartCap = $signal.EndCap = $face.StartCap = $face.EndCap = [LineCap]::Round
$outline = [GraphicsPath]::new()
$outline.AddBezier(106, 265, 106, 246, 112, 188, 119, 140)
$outline.AddBezier(119, 140, 121, 125, 131, 121, 144, 130)
$outline.AddLine(144, 130, 211, 183)
$outline.AddBezier(211, 183, 239, 178, 273, 178, 301, 183)
$outline.AddLine(301, 183, 368, 130)
$outline.AddBezier(368, 130, 381, 121, 391, 125, 393, 140)
$outline.AddBezier(393, 140, 400, 188, 406, 246, 406, 265)
$outline.AddBezier(406, 265, 413, 342, 347, 376, 257, 376)
$outline.AddLine(257, 376, 183, 417)
$outline.AddBezier(183, 417, 170, 424, 164, 418, 167, 406)
$outline.AddLine(167, 406, 177, 363)
$outline.AddBezier(177, 363, 129, 348, 102, 314, 106, 265)
$outline.CloseFigure()
try {
  foreach ($side in 180, 192, 512) {
    $bitmap = [Bitmap]::new($side, $side, [Imaging.PixelFormat]::Format24bppRgb)
    $drawing = [Graphics]::FromImage($bitmap)
    try {
      $drawing.SmoothingMode = [SmoothingMode]::AntiAlias
      $drawing.ScaleTransform($side / 512.0, $side / 512.0)
      $drawing.FillRectangle($sky, $box)
      $drawing.FillPath($cat, $outline)
      foreach ($x in 185, 327) { $drawing.DrawLine($face, $x, 250, $x, 274) }
      $drawing.DrawBezier($face, 228, 296, 239, 317, 273, 317, 284, 296)
      for ($i = 0; $i -lt 3; ++$i) {
        $x = 222 + 34 * $i
        $drawing.DrawLine($signal, $x, 136, $x, (125 - 19 * $i))
      }
      $bitmap.Save((Join-Path $PSScriptRoot "../public/pwa-icon-$side.png"), [Imaging.ImageFormat]::Png)
    } finally { $drawing.Dispose(); $bitmap.Dispose() }
  }
} finally {
  $sky.Dispose(); $cat.Dispose(); $face.Dispose(); $signal.Dispose(); $outline.Dispose()
}
