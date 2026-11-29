function Set-RadioArchiveRegion {
    <#
    .SYNOPSIS
    Changes the regions' data credit, shown wherever a region's map is.

    .DESCRIPTION
    The credit is the map data's licence attribution (ADR 0061), such as
    'Map data (c) State of Example, CC BY 4.0', shown with each map on the
    Listen page, and given to the phone app. '' shows none. It belongs to
    the regions as a whole.

    .EXAMPLE
    Set-RadioArchiveRegion -Attribution 'Map data (c) State of Example, CC BY 4.0'

    .INPUTS
    None. It changes the radio's regions as a whole.

    .OUTPUTS
    RadioArchive.Region, with -PassThru: every region, with the credit. Nothing otherwise.

    .LINK
    Import-RadioArchiveRegion

    .LINK
    Get-RadioArchiveRegion
    #>
    [CmdletBinding(SupportsShouldProcess, ConfirmImpact = 'Medium')]
    [OutputType('RadioArchive.Region')]
    param(
        # The credit (the API's credit), or '' for none. No default.
        [Parameter(Mandatory)]
        [AllowEmptyString()]
        [string] $Attribution,

        # Output every region, with the credit. Off by default.
        [switch] $PassThru
    )
    if (-not $PSCmdlet.ShouldProcess('the regions', "Credit the map data as '$Attribution'")) {
        return
    }
    try {
        $state = Invoke-RaApi -Method PATCH -Path '/api/v1/admin/regions' -Body ([ordered]@{ credit = $Attribution })
        if ($PassThru) {
            foreach ($row in @($state.regions)) {
                if ($null -ne $row) {
                    ConvertTo-RaRegion -Row $row -State $state
                }
            }
        }
    } catch {
        Write-RaError -Cmdlet $PSCmdlet -ErrorRecord $_
    }
}
