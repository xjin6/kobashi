$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$pdfType = [Windows.Data.Pdf.PdfDocument,Windows.Data.Pdf,ContentType=WindowsRuntime]
$optionsType = [Windows.Data.Pdf.PdfPageRenderOptions,Windows.Data.Pdf,ContentType=WindowsRuntime]
$memoryType = [Windows.Storage.Streams.InMemoryRandomAccessStream,Windows.Storage.Streams,ContentType=WindowsRuntime]
$encoderType = [Windows.Graphics.Imaging.BitmapEncoder,Windows.Graphics.Imaging,ContentType=WindowsRuntime]
$extensions = [System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Length -eq 1 }
$operation = $extensions | Where-Object { $_.IsGenericMethod -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation`1' } | Select-Object -First 1
$loadTask = $operation.MakeGenericMethod([Type[]]@($pdfType))
$renderTask = $extensions | Where-Object { !$_.IsGenericMethod -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncAction' } | Select-Object -First 1
# WinRT IClosable projects to IDisposable. Dispatch on the interface even when
# Windows PowerShell exposes the runtime instance as a COM object.
$dispose = [IDisposable].GetMethod('Dispose')

$dir = [Environment]::CurrentDirectory
$pageLimit = [int]$env:KOBASHI_PDF_PAGES
$byteLimit = [long]$env:KOBASHI_PDF_PAGE_BYTES
$remaining = [long]$env:KOBASHI_PDF_TOTAL
$edge = [int]$env:KOBASHI_PDF_EDGE
$encoder = if ($env:KOBASHI_PDF_MIME -eq 'image/png') { $encoderType::PngEncoderId } else { $encoderType::JpegEncoderId }

$file = [IO.File]::OpenRead([IO.Path]::Combine($dir,'input.pdf'))
try {
    $source = [IO.WindowsRuntimeStreamExtensions]::AsRandomAccessStream($file)
    try {
        try {
            $load = $pdfType::LoadFromStreamAsync($source)
            $task = $loadTask.Invoke($null, @($load))
            $task.Wait()
            $document = $task.Result
        } catch { exit 3 }
        $count = [int]$document.PageCount
        if ($count -lt 1 -or $document.IsPasswordProtected) { exit 3 }
        if ($count -gt $pageLimit) { exit 4 }

        for ($i = 0; $i -lt $count; $i++) {
            $page = $document.GetPage([uint32]$i)
            try {
                $width = [double]$page.Size.Width
                $height = [double]$page.Size.Height
                $longest = [Math]::Max($width, $height)
                if ($width -le 0 -or $height -le 0 -or [double]::IsInfinity($longest) -or [double]::IsNaN($longest)) { exit 3 }
                $options = $optionsType::new()
                $options.DestinationWidth = [uint32][Math]::Max(1.0, [Math]::Round($width / $longest * $edge))
                $options.DestinationHeight = [uint32][Math]::Max(1.0, [Math]::Round($height / $longest * $edge))
                $options.BitmapEncoderId = $encoder
                $options.IsIgnoringHighContrast = $true

                $stream = $memoryType::new()
                $reader = $null
                try {
                    $render = $page.RenderToStreamAsync($stream, $options)
                    $renderTask.Invoke($null, @($render)).Wait()
                    $bytes = [long]$stream.Size
                    if ($bytes -le 0 -or $bytes -gt $byteLimit -or $bytes -gt $remaining) { exit 5 }
                    $stream.Seek([uint64]0)
                    $reader = [IO.WindowsRuntimeStreamExtensions]::AsStreamForRead($stream)
                    $path = [IO.Path]::Combine($dir, ('page-{0:d2}' -f ($i + 1)))
                    $dest = [IO.File]::Open($path, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::None)
                    try { $reader.CopyTo($dest) } finally { $dest.Dispose() }
                    $remaining -= $bytes
                } finally {
                    if ($null -ne $reader) { $reader.Dispose() }
                    else { $null = $dispose.Invoke($stream, $null) }
                }
            } finally { $null = $dispose.Invoke($page, $null) }
        }
    } finally { $null = $dispose.Invoke($source, $null) }
} finally { $file.Dispose() }
[Console]::WriteLine($count)
