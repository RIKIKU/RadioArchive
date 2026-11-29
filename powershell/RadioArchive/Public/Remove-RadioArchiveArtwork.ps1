function Remove-RadioArchiveArtwork {
    <#
    .SYNOPSIS
    Takes a talkgroup's or a group's own picture away.

    .DESCRIPTION
    The talkgroup then shows its region's map, else its group's picture,
    else its group's initials (ADR 0061); the group's talkgroups with no
    picture or region of their own show the next group's picture, or
    initials. A picture nothing else has is deleted from the radio.

    .EXAMPLE
    Remove-RadioArchiveArtwork -SystemId 1 -Id 1002

    .EXAMPLE
    Get-RadioArchiveGroup -Name North | Remove-RadioArchiveArtwork

    .INPUTS
    Objects with SystemId and Id properties, such as a RadioArchive.Talkgroup, or with a GroupId property, such as a RadioArchive.Group.

    .OUTPUTS
    RadioArchive.Talkgroup or RadioArchive.Group, with -PassThru: the talkgroup or group without its picture. Nothing otherwise.

    .LINK
    Set-RadioArchiveArtwork
    #>
    [CmdletBinding(SupportsShouldProcess, ConfirmImpact = 'Medium', DefaultParameterSetName = 'Talkgroup')]
    [OutputType('RadioArchive.Talkgroup', 'RadioArchive.Group')]
    param(
        # The talkgroup's system. No default.
        [Parameter(Mandatory, ParameterSetName = 'Talkgroup', ValueFromPipelineByPropertyName)]
        [long] $SystemId,

        # The talkgroup's ID, such as 1001. No default.
        [Parameter(Mandatory, ParameterSetName = 'Talkgroup', ValueFromPipelineByPropertyName)]
        [Alias('Talkgroup')]
        [int] $Id,

        # The group's ID. No default.
        [Parameter(Mandatory, ParameterSetName = 'Group', ValueFromPipelineByPropertyName)]
        [long] $GroupId,

        # Output the talkgroup or group without its picture. Off by default.
        [switch] $PassThru
    )
    process {
        $talkgroup = -not $PSBoundParameters.ContainsKey('GroupId')
        $target = if ($talkgroup) { "talkgroup $Id in system $SystemId" } else { "group $GroupId" }
        if (-not $PSCmdlet.ShouldProcess($target, 'Remove its picture')) {
            return
        }
        try {
            $api = if ($talkgroup) { "/api/v1/admin/systems/$SystemId/talkgroups/$Id/artwork" } else { "/api/v1/admin/groups/$GroupId/artwork" }
            $row = Invoke-RaApi -Method DELETE -Path $api
            if ($PassThru) {
                if ($talkgroup) {
                    ConvertTo-RaTalkgroup -Row $row
                } else {
                    ConvertTo-RaLabel -Row $row -Kind Group
                }
            }
        } catch {
            Write-RaError -Cmdlet $PSCmdlet -ErrorRecord $_ -TargetObject $target
        }
    }
}
