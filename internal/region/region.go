package region

import (
	"sort"
	"strings"
)

// Names identify the observed Cloudflare data center, not the trace client's IP.
var locations = map[string]string{
	"HKG": "中国香港", "MFM": "中国澳门", "TPE": "中国台湾台北", "KHH": "中国台湾高雄",
	"PEK": "中国北京", "PKX": "中国北京", "TSN": "中国天津", "SJW": "中国石家庄",
	"SHA": "中国上海", "PVG": "中国上海", "CAN": "中国广州", "SZX": "中国深圳",
	"FOC": "中国福州", "XMN": "中国厦门", "HGH": "中国杭州", "NKG": "中国南京",
	"WUH": "中国武汉", "CGO": "中国郑州", "CSX": "中国长沙", "CTU": "中国成都",
	"CKG": "中国重庆", "XIY": "中国西安", "TNA": "中国济南", "TAO": "中国青岛",
	"DLC": "中国大连", "SHE": "中国沈阳", "HRB": "中国哈尔滨", "KMG": "中国昆明",
	"NNG": "中国南宁", "HAK": "中国海口", "LHW": "中国兰州", "URC": "中国乌鲁木齐",
	"NRT": "日本东京", "HND": "日本东京", "KIX": "日本大阪", "FUK": "日本福冈", "OKA": "日本冲绳",
	"ICN": "韩国首尔", "GMP": "韩国首尔", "PUS": "韩国釜山", "SIN": "新加坡",
	"BKK": "泰国曼谷", "CNX": "泰国清迈", "HAN": "越南河内", "SGN": "越南胡志明市", "DAD": "越南岘港",
	"KUL": "马来西亚吉隆坡", "JHB": "马来西亚新山", "PEN": "马来西亚槟城", "MNL": "菲律宾马尼拉", "CEB": "菲律宾宿务",
	"CGK": "印度尼西亚雅加达", "DPS": "印度尼西亚巴厘岛", "SUB": "印度尼西亚泗水",
	"PNH": "柬埔寨金边", "RGN": "缅甸仰光", "VTE": "老挝万象",
	"BOM": "印度孟买", "DEL": "印度新德里", "MAA": "印度金奈", "BLR": "印度班加罗尔",
	"HYD": "印度海得拉巴", "CCU": "印度加尔各答", "AMD": "印度艾哈迈达巴德", "CMB": "斯里兰卡科伦坡",
	"DAC": "孟加拉国达卡", "KTM": "尼泊尔加德满都", "KHI": "巴基斯坦卡拉奇", "LHE": "巴基斯坦拉合尔", "ISB": "巴基斯坦伊斯兰堡",
	"ULN": "蒙古乌兰巴托", "ALA": "哈萨克斯坦阿拉木图", "TAS": "乌兹别克斯坦塔什干",
	"LAX": "美国洛杉矶", "SJC": "美国圣何塞", "SFO": "美国旧金山", "SEA": "美国西雅图", "PDX": "美国波特兰",
	"SMF": "美国萨克拉门托", "SAN": "美国圣迭戈", "PHX": "美国凤凰城", "LAS": "美国拉斯维加斯",
	"SLC": "美国盐湖城", "DEN": "美国丹佛", "DFW": "美国达拉斯", "IAH": "美国休斯敦", "AUS": "美国奥斯汀", "SAT": "美国圣安东尼奥",
	"ORD": "美国芝加哥", "MSP": "美国明尼阿波利斯", "STL": "美国圣路易斯", "MCI": "美国堪萨斯城", "OMA": "美国奥马哈",
	"ATL": "美国亚特兰大", "MIA": "美国迈阿密", "TPA": "美国坦帕", "MCO": "美国奥兰多", "JAX": "美国杰克逊维尔",
	"CLT": "美国夏洛特", "RDU": "美国罗利", "BNA": "美国纳什维尔", "MEM": "美国孟菲斯",
	"IAD": "美国阿什本", "DCA": "美国华盛顿", "EWR": "美国纽瓦克", "JFK": "美国纽约", "LGA": "美国纽约",
	"BOS": "美国波士顿", "PHL": "美国费城", "PIT": "美国匹兹堡", "DTW": "美国底特律", "CLE": "美国克利夫兰", "CMH": "美国哥伦布",
	"IND": "美国印第安纳波利斯", "HNL": "美国檀香山", "ANC": "美国安克雷奇", "GUM": "美国关岛",
	"YYZ": "加拿大多伦多", "YUL": "加拿大蒙特利尔", "YVR": "加拿大温哥华", "YYC": "加拿大卡尔加里",
	"YEG": "加拿大埃德蒙顿", "YOW": "加拿大渥太华", "YWG": "加拿大温尼伯", "YHZ": "加拿大哈利法克斯",
	"MEX": "墨西哥墨西哥城", "QRO": "墨西哥克雷塔罗", "GDL": "墨西哥瓜达拉哈拉", "MTY": "墨西哥蒙特雷",
	"LHR": "英国伦敦", "MAN": "英国曼彻斯特", "EDI": "英国爱丁堡", "DUB": "爱尔兰都柏林",
	"FRA": "德国法兰克福", "MUC": "德国慕尼黑", "HAM": "德国汉堡", "TXL": "德国柏林", "BER": "德国柏林", "DUS": "德国杜塞尔多夫",
	"AMS": "荷兰阿姆斯特丹", "CDG": "法国巴黎", "MRS": "法国马赛", "LYS": "法国里昂", "BOD": "法国波尔多",
	"MAD": "西班牙马德里", "BCN": "西班牙巴塞罗那", "LIS": "葡萄牙里斯本", "MXP": "意大利米兰", "FCO": "意大利罗马", "PMO": "意大利巴勒莫",
	"ZRH": "瑞士苏黎世", "GVA": "瑞士日内瓦", "VIE": "奥地利维也纳", "BRU": "比利时布鲁塞尔",
	"CPH": "丹麦哥本哈根", "ARN": "瑞典斯德哥尔摩", "OSL": "挪威奥斯陆", "HEL": "芬兰赫尔辛基", "KEF": "冰岛雷克雅未克",
	"WAW": "波兰华沙", "PRG": "捷克布拉格", "BUD": "匈牙利布达佩斯", "OTP": "罗马尼亚布加勒斯特", "SOF": "保加利亚索非亚",
	"ATH": "希腊雅典", "SKG": "希腊塞萨洛尼基", "BEG": "塞尔维亚贝尔格莱德", "ZAG": "克罗地亚萨格勒布",
	"TLL": "爱沙尼亚塔林", "RIX": "拉脱维亚里加", "VNO": "立陶宛维尔纽斯", "KBP": "乌克兰基辅", "KIV": "摩尔多瓦基希讷乌", "LUX": "卢森堡",
	"IST": "土耳其伊斯坦布尔", "DME": "俄罗斯莫斯科", "SVO": "俄罗斯莫斯科", "LED": "俄罗斯圣彼得堡",
	"KJA": "俄罗斯克拉斯诺亚尔斯克", "OVB": "俄罗斯新西伯利亚", "SVX": "俄罗斯叶卡捷琳堡",
	"DXB": "阿联酋迪拜", "AUH": "阿联酋阿布扎比", "DOH": "卡塔尔多哈", "BAH": "巴林麦纳麦",
	"RUH": "沙特阿拉伯利雅得", "JED": "沙特阿拉伯吉达", "DMM": "沙特阿拉伯达曼", "KWI": "科威特", "MCT": "阿曼马斯喀特",
	"TLV": "以色列特拉维夫", "AMM": "约旦安曼", "BEY": "黎巴嫩贝鲁特", "TBS": "格鲁吉亚第比利斯", "EVN": "亚美尼亚埃里温", "GYD": "阿塞拜疆巴库",
	"SYD": "澳大利亚悉尼", "MEL": "澳大利亚墨尔本", "BNE": "澳大利亚布里斯班", "PER": "澳大利亚珀斯", "ADL": "澳大利亚阿德莱德", "CBR": "澳大利亚堪培拉",
	"AKL": "新西兰奥克兰", "CHC": "新西兰基督城", "WLG": "新西兰惠灵顿", "NAN": "斐济楠迪", "PPT": "法属波利尼西亚帕皮提", "NOU": "新喀里多尼亚努美阿",
	"GRU": "巴西圣保罗", "GIG": "巴西里约热内卢", "BSB": "巴西巴西利亚", "FOR": "巴西福塔莱萨", "POA": "巴西阿雷格里港", "CWB": "巴西库里蒂巴", "CNF": "巴西贝洛奥里藏特", "REC": "巴西累西腓",
	"SCL": "智利圣地亚哥", "EZE": "阿根廷布宜诺斯艾利斯", "BOG": "哥伦比亚波哥大", "MDE": "哥伦比亚麦德林",
	"LIM": "秘鲁利马", "UIO": "厄瓜多尔基多", "GYE": "厄瓜多尔瓜亚基尔", "MVD": "乌拉圭蒙得维的亚", "ASU": "巴拉圭亚松森",
	"PTY": "巴拿马城", "SJO": "哥斯达黎加圣何塞", "GUA": "危地马拉城", "SAL": "萨尔瓦多圣萨尔瓦多", "SDQ": "多米尼加圣多明各", "SJU": "波多黎各圣胡安", "KIN": "牙买加金斯敦",
	"JNB": "南非约翰内斯堡", "CPT": "南非开普敦", "DUR": "南非德班", "NBO": "肯尼亚内罗毕", "MBA": "肯尼亚蒙巴萨",
	"LOS": "尼日利亚拉各斯", "ABV": "尼日利亚阿布贾", "ACC": "加纳阿克拉", "CAI": "埃及开罗", "CMN": "摩洛哥卡萨布兰卡", "TUN": "突尼斯", "ALG": "阿尔及利亚阿尔及尔",
	"DKR": "塞内加尔达喀尔", "DAR": "坦桑尼亚达累斯萨拉姆", "KGL": "卢旺达基加利", "EBB": "乌干达恩德培", "ADD": "埃塞俄比亚亚的斯亚贝巴", "MRU": "毛里求斯", "RUN": "留尼汪圣但尼",
}

func Name(colo string) string {
	if name := locations[strings.ToUpper(strings.TrimSpace(colo))]; name != "" {
		return name
	}
	return "未知地区"
}

// Resolve accepts a known colo or a canonical region, including the unknown group.
func Resolve(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if name := locations[strings.ToUpper(value)]; name != "" {
		return name, true
	}
	if value == "未知地区" {
		return value, true
	}
	for _, name := range locations {
		if name == value {
			return name, true
		}
	}
	return "", false
}

func Names() []string {
	seen := map[string]bool{"未知地区": true}
	for _, name := range locations {
		seen[name] = true
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
