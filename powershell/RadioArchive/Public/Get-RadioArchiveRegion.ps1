function Get-RadioArchiveRegion {
    <#
    .SYNOPSIS
    Gets the regions talkgroups can name, whose maps are their pictures.

    .DESCRIPTION
    Lists the regions from the GeoJSON file last imported (ADR 0061), each
    with how many talkgroups name it, and the data's credit, which shows
    wherever a map is. A talkgroup with no picture of its own shows its
    region's map, drawn by the radio.

    .EXAMPLE
    Get-RadioArchiveRegion -Name 'District*'

    .EXAMPLE
    Get-RadioArchiveRegion | Where-Object -Property Talkgroups -EQ 0

    The regions no talkgroup names.

    .INPUTS
    System.String. Objects with a Name property.

    .OUTPUTS
    RadioArchive.Region. Name, Talkgroups, Credit and Version.

    .LINK
    Import-RadioArchiveRegion

    .LINK
    Set-RadioArchiveTalkgroup
    #>
    [CmdletBinding()]
    [OutputType('RadioArchive.Region')]
    param(
        # Their names. Wildcards are allowed. Default: every region.
        [Parameter(ValueFromPipelineByPropertyName)]
        [SupportsWildcards()]
        [string[]] $Name
    )
    process {
        try {
            $state = Invoke-RaApi -Method GET -Path '/api/v1/admin/regions'
            foreach ($row in @($state.regions)) {
                if ($null -ne $row -and (Test-RaWildcard -Value $row.name -Pattern $Name)) {
                    ConvertTo-RaRegion -Row $row -State $state
                }
            }
        } catch {
            Write-RaError -Cmdlet $PSCmdlet -ErrorRecord $_
        }
    }
}
