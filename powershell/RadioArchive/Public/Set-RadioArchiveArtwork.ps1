function Set-RadioArchiveArtwork {
    <#
    .SYNOPSIS
    Uploads a talkgroup's or a group's picture: the call artwork phones and the Listen page show.

    .DESCRIPTION
    Sends a PNG, JPEG, WebP or SVG file of up to 8 MB (ADR 0061). The radio
    centres it on a square, keeps it at most 1,024 px a side, and draws an
    SVG to a PNG. The ideal is square, at least 512 x 512 px, and for a
    logo a PNG or SVG with a clear background. Warnings say when it's
    smaller than that or not square.

    A call's picture is its talkgroup's own; else its region's map; else
    its first group's picture (an agency's logo); else a tile of its
    group's initials. A logo is its owner's trademark: use one only where
    you may.

    .EXAMPLE
    Set-RadioArchiveArtwork -GroupId 3 -Path ./example-fire-service.svg

    Gives group 3 its logo.

    .EXAMPLE
    Get-RadioArchiveTalkgroup -Id 1002 | Set-RadioArchiveArtwork -Path ./fireground.png -PassThru

    .INPUTS
    Objects with SystemId and Id properties, such as a RadioArchive.Talkgroup, or with a GroupId property, such as a RadioArchive.Group.

    .OUTPUTS
    RadioArchive.Talkgroup or RadioArchive.Group, with -PassThru: the talkgroup or group with its picture. Nothing otherwise.

    .LINK
    Remove-RadioArchiveArtwork

    .LINK
    Import-RadioArchiveRegion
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

        # The picture's file: PNG, JPEG, WebP or SVG. No default.
        [Parameter(Mandatory)]
        [string] $Path,

        # Output the talkgroup or group with its picture. Off by default.
        [switch] $PassThru
    )
    process {
        $file = $PSCmdlet.GetUnresolvedProviderPathFromPSPath($Path)
        if (-not (Test-Path -LiteralPath $file -PathType Leaf)) {
            Write-RaError -Cmdlet $PSCmdlet -ErrorRecord (New-RaErrorRecord -ErrorId 'no_such_file' -Category ObjectNotFound -Message "There's no file $file.") -TargetObject $Path
            return
        }
        $talkgroup = -not $PSBoundParameters.ContainsKey('GroupId')
        $target = if ($talkgroup) { "talkgroup $Id in system $SystemId" } else { "group $GroupId" }
        if (-not $PSCmdlet.ShouldProcess($target, "Upload $file as its picture")) {
            return
        }
        try {
            $api = if ($talkgroup) { "/api/v1/admin/systems/$SystemId/talkgroups/$Id/artwork" } else { "/api/v1/admin/groups/$GroupId/artwork" }
            $reply = Invoke-RaApi -Method PUT -Path $api -InFile $file
            foreach ($note in @($reply.notes)) {
                if ($note) {
                    Write-Warning -Message $note
                }
            }
            if ($PassThru) {
                if ($talkgroup) {
                    ConvertTo-RaTalkgroup -Row $reply.talkgroup
                } else {
                    ConvertTo-RaLabel -Row $reply.group -Kind Group
                }
            }
        } catch {
            Write-RaError -Cmdlet $PSCmdlet -ErrorRecord $_ -TargetObject $target
        }
    }
}
