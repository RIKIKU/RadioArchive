function Get-RadioArchiveRegionSuggestion {
    <#
    .SYNOPSIS
    Gets regions suggested for talkgroups that name none, from their labels and names.

    .DESCRIPTION
    Suggests a region for each talkgroup with none that one region fits
    best (ADR 0061): 'VF08 - Dispatch' fits 'District 8' by its number,
    'Dispatch North' fits 'North' by its words. Nothing is set: give a
    talkgroup its region with Set-RadioArchiveTalkgroup -Region, one at a
    time, after checking it.

    .EXAMPLE
    Get-RadioArchiveRegionSuggestion

    .EXAMPLE
    Get-RadioArchiveRegionSuggestion | ForEach-Object -Process { Set-RadioArchiveTalkgroup -SystemId $_.SystemId -Id $_.Id -Region $_.Region -Confirm }

    Asks about each suggestion, and sets those confirmed.

    .INPUTS
    None. It reads the radio's talkgroups and regions as a whole.

    .OUTPUTS
    RadioArchive.RegionSuggestion. SystemId, Id, Label, Name, State, Region and Why (the part of the label or name that fits).

    .LINK
    Set-RadioArchiveTalkgroup

    .LINK
    Import-RadioArchiveRegion
    #>
    [CmdletBinding()]
    [OutputType('RadioArchive.RegionSuggestion')]
    param()
    try {
        foreach ($row in @(Invoke-RaApi -Method GET -Path '/api/v1/admin/regions/suggestions')) {
            if ($null -ne $row) {
                ConvertTo-RaRegionSuggestion -Row $row
            }
        }
    } catch {
        Write-RaError -Cmdlet $PSCmdlet -ErrorRecord $_
    }
}
