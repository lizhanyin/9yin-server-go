package entergen

// forcerec.go 势力记录 ForceRec（官方 0x0A 表下标 327，两列 word＝势力号 / 标志）：登录段按
// 挂载计划整表推（官服 完整引导-女 S#556–#875：320 行、一行一帧）。官服是分块推的
//（行 0–59、125–188、60–124、189–319），帧里带行号、客户端按行号落格，这里按行号顺序推，
// 落格一样。
//
// 客户端判「这只 NPC 能不能打」（fxgamelogic.dll CanAttackNpc，2026-12-21 反汇编）：CantBeAttack>0
// 不能打；目标在客户端静态表里的 script 是 AttackNpc / ConvoyNpc / SkinableNpc / PlayActNpc /
// ZLCLPlunderNpc 的一律能打（护院、杀手这类）；其余（迟谷、韩枫这类 BossNpc）要看目标 SelfForceID
// 在这张表里的标志——标志 0 才算敌对。表里没有这一行＝不可攻击：目标框按「友方」画绿血条
//（old_form_main_select.lua:422-432 与 611-615）。本服此前这张表只挂载不推行，BossNpc 类一律绿条。
//
// 表是官服新号样本逐行抄的（没有势力的号）：标志只从反汇编读到「0＝敌对」，势力号的分段与标志
// 的来源没查；玩家的势力关系变了官服推的是不是另一张，没样本。

import (
	"strconv"
	"strings"
)

// forceRecTable 官服的「势力号 标志」对，按行号排好（一行 16 对，下标＝行号）。
const forceRecTable = `	1 0 2 1 101 1 102 1 103 1 104 1 105 1 106 1 107 1 108 1 109 1 110 1 401 1 120 1 301 1 302 1
	91 0 201 1 202 1 203 1 111 1 501 0 502 0 503 0 504 0 505 0 506 0 507 0 508 0 509 0 510 0 511 0
	512 0 513 0 514 0 515 0 516 0 517 0 518 0 519 0 520 0 521 0 522 0 523 0 524 0 525 0 526 0 527 0
	528 0 529 0 530 0 531 0 532 0 533 0 534 0 535 0 536 0 537 0 538 0 539 0 540 0 541 0 542 0 543 0
	544 0 545 0 546 0 547 0 548 0 549 0 550 0 551 0 699 1 698 0 701 1 702 1 703 1 704 1 705 1 706 1
	707 0 951 0 999 1 721 1 722 1 723 1 900 0 901 1 711 0 712 1 552 0 1310 1 1311 1 961 0 601 1 602 1
	555 1 556 0 713 1 714 1 715 0 716 1 1421 0 1422 1 1423 1 112 1 113 1 114 1 115 1 116 1 117 1 118 1
	119 1 558 0 996 0 997 1 1401 1 1402 1 1403 1 1404 1 1405 1 1406 1 1407 1 1408 1 1409 1 1410 0 1411 0 1412 0
	1413 0 1414 0 1415 0 1416 0 1417 0 1418 0 1419 0 1420 0 553 0 554 0 603 1 604 1 80 0 81 1 959 0 962 1
	965 0 966 0 967 1 800 1 801 1 802 1 803 1 804 1 805 1 806 1 807 1 808 1 809 1 810 1 811 1 812 1
	813 1 814 1 815 1 816 1 817 1 818 1 819 1 820 1 821 1 822 0 823 1 824 1 825 1 826 0 827 1 828 1
	829 1 830 1 831 1 832 1 833 1 834 1 835 1 836 1 837 1 838 1 839 1 840 1 841 1 842 1 843 1 844 1
	845 1 846 1 847 1 848 1 849 1 850 1 1500 1 1501 1 1600 1 1602 1 1603 1 1651 1 1652 1 605 1 1502 1 1503 1
	1504 1 1505 1 1506 1 606 0 607 0 608 1 609 1 610 0 611 1 612 0 613 0 614 1 615 0 616 1 1510 1 1511 1
	617 0 618 1 619 1 620 0 621 1 1512 0 622 1 623 1 1513 1 1514 1 1515 1 1516 1 1517 1 1518 1 1519 1 1520 1
	1521 1 1522 1 1523 1 1524 1 1525 1 1526 1 1527 1 1528 1 1529 1 1530 1 1531 1 1532 1 1533 1 624 1 625 0 626 0
	627 0 628 1 629 0 630 0 631 1 632 0 633 0 634 1 635 0 636 1 637 1 638 1 639 1 640 1 641 0 642 1
	643 1 644 1 649 1 650 1 651 1 652 0 653 1 654 1 655 1 656 1 657 0 658 0 659 0 660 0 661 1 662 1
	663 1 664 0 665 0 121 1 670 1 671 1 672 1 673 1 674 1 675 1 676 1 677 1 678 1 679 1 680 1 681 1
	682 1 683 1 684 1 685 1 686 1 687 1 688 1 689 1 690 1 691 1 692 1 693 1 694 0 695 1 696 1 697 1`

// forceRecPairs 解析后的（势力号, 标志），下标＝行号。
var forceRecPairs = parseForceRec(forceRecTable)

func parseForceRec(text string) [][2]uint32 {
	fields := strings.Fields(text)
	pairs := make([][2]uint32, 0, len(fields)/2)
	for i := 0; i+1 < len(fields); i += 2 {
		force, err := strconv.ParseUint(fields[i], 10, 16)
		if err != nil {
			panic("entergen: ForceRec 势力号 " + fields[i] + ": " + err.Error())
		}
		flag, err := strconv.ParseUint(fields[i+1], 10, 16)
		if err != nil {
			panic("entergen: ForceRec 标志 " + fields[i+1] + ": " + err.Error())
		}
		pairs = append(pairs, [2]uint32{uint32(force), uint32(flag)})
	}
	return pairs
}

// forceRecRows ForceRec 整表：一行一帧（官服同形）。
func forceRecRows(ctx Context, recordIndex uint16) ([][]byte, error) {
	frames := make([][]byte, 0, len(forceRecPairs))
	for row, pair := range forceRecPairs {
		frame, err := RecordAddRowFrame(ctx.Identity.ObjectID, ctx.Identity.OwnerID, recordIndex, uint16(row),
			[]RecordCell{RecordInt(pair[0]), RecordInt(pair[1])})
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}
