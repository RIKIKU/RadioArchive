function Import-RadioArchiveRegion {
    <#
    .SYNOPSIS
    Imports the regions talkgroups can name from a GeoJSON file, such as a fire service's districts.

    .DESCRIPTION
    Sends a GeoJSON FeatureCollection in longitude and latitude (WGS 84),
    up to 64 MB, such as a state's open data (ADR 0061). Each feature
    with a Polygon or MultiPolygon is a region, named by -NameProperty, or
    by the property that names every feature differently. The radio keeps
    the outlines simplified for drawing, and draws each region's map in the
    app's colours, zoomed out to show the land around it.

    The file's regions take the place of those there were: talkgroups keep
    regions of the same name, and those naming a region the file leaves out
    name none. Give the data's licence credit with -Attribution (or
    Set-RadioArchiveRegion): it shows wherever a map is.

    .EXAMPLE
    Import-RadioArchiveRegion -Path ./districts.geojson -NameProperty district -Attribution 'Map data (c) State of Example, CC BY 4.0'

    .EXAMPLE
    Get-RadioArchiveRegionSuggestion | ForEach-Object -Process { Set-RadioArchiveTalkgroup -SystemId $_.SystemId -Id $_.Id -Region $_.Region -WhatIf }

    After an import: what the suggested regions would do, one talkgroup at a time.

    .INPUTS
    System.String. Objects with a Path or FullName property, such as Get-ChildItem's files.

    .OUTPUTS
    RadioArchive.Region. One per region, as imported.

    .LINK
    Get-RadioArchiveRegion

    .LINK
    Get-RadioArchiveRegionSuggestion
    #>
    [CmdletBinding(SupportsShouldProcess, ConfirmImpact = 'Medium')]
    [OutputType('RadioArchive.Region')]
    param(
        # The GeoJSON file. No default. No wildcards.
        [Parameter(Mandatory, ValueFromPipeline, ValueFromPipelineByPropertyName)]
        [Alias('FullName')]
        [string] $Path,

        # The features' property that holds each region's name. Default: the
        # one that names every feature differently, preferring one called
        # name.
        [string] $NameProperty,

        # The data's licence credit (the API's credit), shown wherever a map
        # is. Default: unchanged.
        [AllowEmptyString()]
        [string] $Attribution
    )
    process {
        try {
            $file = $PSCmdlet.GetUnresolvedProviderPathFromPSPath($Path)
            if (-not (Test-Path -LiteralPath $file -PathType Leaf)) {
                throw (New-RaErrorRecord -ErrorId 'no_such_file' -Category ObjectNotFound -Message "There's no file $file.")
            }
            if (-not $PSCmdlet.ShouldProcess($file, 'Import its regions in place of the regions there are')) {
                return
            }
            $query = [ordered]@{}
            if ($NameProperty) {
                $query.name_property = $NameProperty
            }
            $reply = Invoke-RaApi -Method PUT -Path '/api/v1/admin/regions' -Query $query -InFile $file
            if ($reply.skipped) {
                Write-Warning -Message "$($reply.skipped) features had no outline or name, and were left out."
            }
            if (@($reply.removed).Count -gt 0) {
                Write-Warning -Message "Regions the file left out are gone: $(@($reply.removed) -join ', '); $($reply.talkgroups_cleared) talkgroups named them, and now name none."
            }
            if ($PSBoundParameters.ContainsKey('Attribution')) {
                $null = Invoke-RaApi -Method PATCH -Path '/api/v1/admin/regions' -Body ([ordered]@{ credit = $Attribution })
            }
            $state = Invoke-RaApi -Method GET -Path '/api/v1/admin/regions'
            foreach ($row in @($state.regions)) {
                if ($null -ne $row) {
                    ConvertTo-RaRegion -Row $row -State $state
                }
            }
        } catch {
            Write-RaError -Cmdlet $PSCmdlet -ErrorRecord $_ -TargetObject $Path
        }
    }
}
