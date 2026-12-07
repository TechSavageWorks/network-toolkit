# Native and Classic integration verification

The December 6 report covers ten pull requests. The integration status below records verified results separately from remaining acceptance work. Use the linked PR and workflow for the current commit and test results.

| Item | Integration checkpoint |
| --- | --- |
| [Universal highlighting, #320](https://github.com/TechSavageWorks/network-toolkit/pull/320) | Merged and published in 1.21.136 Beta. |
| [Conditional SFTP tab, #312](https://github.com/TechSavageWorks/network-toolkit/pull/312) | Merged at b827d774 after both hosted checks passed. Release verification is pending. |
| [Terminal hover and copy, #319](https://github.com/TechSavageWorks/network-toolkit/pull/319) | Check highlighted values, selection, confirmation and remote mouse handling. |
| [Terminal menus, #322](https://github.com/TechSavageWorks/network-toolkit/pull/322) | Depends on #319. Check choices, scrolling and actions in split and detached windows. |
| [Terminal names, #323](https://github.com/TechSavageWorks/network-toolkit/pull/323) | Check manual labels, detected names and address fallback through reconnect and detachment. |
| [Explorer and file transfers, #324](https://github.com/TechSavageWorks/network-toolkit/pull/324) | Verify source and destination bytes with synthetic endpoints and hosted Windows. |
| [Native layout, #314](https://github.com/TechSavageWorks/network-toolkit/pull/314) | Compare actual Classic and Native captures in both themes. |
| [Editor startup, #176](https://github.com/TechSavageWorks/network-toolkit/pull/176) | Check transfer to a newly launched editor on hosted Windows. |
| [Editor ownership, #321](https://github.com/TechSavageWorks/network-toolkit/pull/321) | Depends on #176. Verify acknowledgement, rollback and Classic interoperability. |
| [Editor stylesheet, #178](https://github.com/TechSavageWorks/network-toolkit/pull/178) | Check the stylesheet guard and browser trace with the current editor. |

[Windows terminal reliability PR #129](https://github.com/TechSavageWorks/network-toolkit/pull/129) passed its [post-merge Checks run](https://github.com/TechSavageWorks/network-toolkit/actions/runs/47735664545).
