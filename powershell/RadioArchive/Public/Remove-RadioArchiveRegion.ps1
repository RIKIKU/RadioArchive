function Remove-RadioArchiveRegion {
    <#
    .SYNOPSIS
    Removes every region: talkgroups that name one name none.

    .DESCRIPTION
    Deletes the regions imported with Import-RadioArchiveRegion (ADR
    0061). Talkgroups that named one show their group's picture or
    initials instead. Asks first (ConfirmImpact High), as a deletion does:
    -Confirm:$false doesn't ask.

    .EXAMPLE
    Remove-RadioArchiveRegion -WhatIf

    .INPUTS
    None. It removes the radio's regions as a whole.

    .OUTPUTS
    RadioArchive.Region, with -PassThru: every region left, which is none. Nothing otherwise.

    .LINK
    Import-RadioArchiveRegion
    #>
    [CmdletBinding(SupportsShouldProcess, ConfirmImpact = 'High')]
    [OutputType('RadioArchive.Region')]
    param(
        # Output the regions left: none. Off by default.
        [switch] $PassThru
    )
    if (-not $PSCmdlet.ShouldProcess('every region', 'Remove')) {
        return
    }
    try {
        $reply = Invoke-RaApi -Method DELETE -Path '/api/v1/admin/regions'
        if ($reply.talkgroups_cleared) {
            Write-Verbose -Message "$($reply.talkgroups_cleared) talkgroups named a region, and now name none."
        }
        if ($PassThru) {
            $state = Invoke-RaApi -Method GET -Path '/api/v1/admin/regions'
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
