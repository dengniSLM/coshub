"""
Cosplay / 二次元写真专属中文结构化视觉语义分类词典 (Cosplay Visual Taxonomy)

设计原理：
- 基于 Chinese-CLIP 多模态对齐特征空间，每个视觉标签配备多组高质量中文写真描述模板 (Prompt Ensemble)；
- 服务启动时通过文本塔一次性编码并 L2 归一化为 [N, 512] 标签原型矩阵；
- 图片提取出 512 维视觉向量后，仅需一次矩阵点积 (< 0.1ms) 即可获得多维度高置信度视觉标签，
  且后续增删改标签词典时，全库 14.4 万张存量图片向量无需重新跑视觉推理即可瞬间重算标签。
"""

from __future__ import annotations

from dataclasses import dataclass
from typing import Dict, List, Sequence
import numpy as np


@dataclass(frozen=True)
class VisualTagSpec:
    name: str
    category: str  # "outfit" | "detail" | "hair" | "scene"
    prompts: Sequence[str]


VISUAL_TAXONOMY: List[VisualTagSpec] = [
    # ==================== 1. 服饰风格 (outfit: 26 项) ====================
    VisualTagSpec("女仆装", "outfit", ["身穿黑白女仆装围裙的少女写真", "女仆装扮 cosplay 蕾丝围裙照片"]),
    VisualTagSpec("水手服", "outfit", ["身穿日系水手服领结百褶裙的少女写真", "校园水手服 cosplay 照片"]),
    VisualTagSpec("JK制服", "outfit", ["身穿格裙衬衫西装 JK 制服的少女写真", "日系高中女生制服写真"]),
    VisualTagSpec("兔女郎", "outfit", ["身穿紧身兔女郎连体衣的性感写真", "兔女郎装扮 cosplay 照片"]),
    VisualTagSpec("旗袍", "outfit", ["身穿中式开叉旗袍的少女写真", "华丽丝绸旗袍唐装 cosplay 照片"]),
    VisualTagSpec("泳装", "outfit", ["身穿泳衣泳装的少女写真", "清凉连体泳装写真照片"]),
    VisualTagSpec("比基尼", "outfit", ["身穿分体比基尼泳装的少女写真", "海滩泳池比基尼性感写真"]),
    VisualTagSpec("死库水", "outfit", ["身穿深蓝色日式校园连体死库水泳衣的写真", "紧身死库水泳装照片"]),
    VisualTagSpec("巫女服", "outfit", ["身穿红白神社巫女服的少女写真", "日式绯袴巫女 cosplay 照片"]),
    VisualTagSpec("和服", "outfit", ["身穿日式印花和服浴衣腰带的少女写真", "传统和服花魁写真照片"]),
    VisualTagSpec("汉服", "outfit", ["身穿飘逸古风汉服长裙的少女写真", "中国古典仙侠汉服写真照片"]),
    VisualTagSpec("婚纱", "outfit", ["身穿纯白蕾丝头纱婚纱礼服的少女写真", "梦幻白色新娘婚纱写真"]),
    VisualTagSpec("晚礼服", "outfit", ["身穿华丽优雅露肩晚礼服长裙的写真", "高贵丝绒礼服裙人像写真"]),
    VisualTagSpec("修女服", "outfit", ["身穿黑白教会修女头纱长袍的少女写真", "暗黑修女装 cosplay 照片"]),
    VisualTagSpec("洛丽塔", "outfit", ["身穿华丽荷叶边蕾丝蓬蓬裙洛丽塔的少女写真", "哥特甜美 Lolita 洋装写真"]),
    VisualTagSpec("护士装", "outfit", ["身穿护士服护士帽的少女写真", "医院主题白色粉色护士装 cosplay"]),
    VisualTagSpec("OL职业装", "outfit", ["身穿白衬衫包臀裙西装的职场 OL 写真", "办公室秘书职业套装写真"]),
    VisualTagSpec("机能赛博", "outfit", ["身穿未来科技机能风战术服装的 cosplay 写真", "赛博朋克机械装甲战斗服"]),
    VisualTagSpec("体操服", "outfit", ["身穿运动体操服短裤的少女写真", "活力运动风健身服写真"]),
    VisualTagSpec("针织毛衣", "outfit", ["身穿温柔宽松针织毛衣开衫的少女写真", "露背高领毛衣居家写真"]),
    VisualTagSpec("私服睡衣", "outfit", ["身穿蕾丝真丝吊带睡衣家居服的少女写真", "慵懒卧室宽松衬衫私服写真"]),
    VisualTagSpec("连衣白裙", "outfit", ["身穿清纯飘逸白色连衣长裙的少女写真", "纯欲白色夏日连衣裙人像"]),
    VisualTagSpec("皮衣紧身衣", "outfit", ["身穿光泽漆皮乳胶紧身衣的 cosplay 写真", "黑色皮衣战斗紧身服写真"]),
    VisualTagSpec("魔法礼装", "outfit", ["身穿奇幻魔法师斗篷法袍的二次元 cosplay 写真", "华丽欧式宫廷奇幻角色服装"]),
    VisualTagSpec("警服军装", "outfit", ["身穿制服大檐帽军装警服的帅气 cosplay 写真", "战术制服女警装扮写真"]),
    VisualTagSpec("圣诞装", "outfit", ["身穿红白毛绒圣诞老人裙装的少女写真", "圣诞节麋鹿主题 cosplay 写真"]),

    # ==================== 2. 穿搭细节与配饰 (detail: 20 项) ====================
    VisualTagSpec("黑丝", "detail", ["穿着黑色丝袜美腿特写的写真", "薄透黑色连裤袜长腿人像"]),
    VisualTagSpec("白丝", "detail", ["穿着白色丝袜美腿的少女写真", "纯白连裤袜长筒袜人像照片"]),
    VisualTagSpec("渔网袜", "detail", ["穿着黑色网格渔网袜的性感写真", "镂空网眼丝袜穿搭特写"]),
    VisualTagSpec("吊带袜", "detail", ["大腿系着蕾丝吊带袜腿环的写真", "吊袜带与长筒丝袜穿搭"]),
    VisualTagSpec("过膝袜", "detail", ["穿着大腿过膝长筒袜绝对领域的少女写真", "学院风小腿袜过膝袜照片"]),
    VisualTagSpec("裸足", "detail", ["赤脚裸足玉足特写的少女写真", "光脚踩在地板床单或沙滩上的人像"]),
    VisualTagSpec("高跟鞋", "detail", ["穿着精致细跟高跟鞋的女性写真", "漆皮高跟凉鞋长腿穿搭"]),
    VisualTagSpec("长靴", "detail", ["穿着皮革过膝长靴马丁靴的 cosplay 写真", "帅气高筒靴造型人像"]),
    VisualTagSpec("猫耳", "detail", ["头戴毛绒猫耳发箍的猫娘 cosplay 写真", "可爱兽耳猫咪少女装扮"]),
    VisualTagSpec("兔耳", "detail", ["头戴长长兔耳朵发箍的少女写真", "白色或黑色兔耳头饰造型"]),
    VisualTagSpec("狐狸兽耳", "detail", ["头戴毛茸茸狐狸耳朵与蓬松大尾巴的 cosplay 写真", "兽娘耳朵尾巴造型"]),
    VisualTagSpec("眼镜", "detail", ["戴着金属框或黑框眼镜的知性少女写真", "眼镜娘人像特写照片"]),
    VisualTagSpec("眼罩蒙眼", "detail", ["戴着蕾丝蒙眼布或独眼眼罩的神秘 cosplay 写真", "遮眼造型人像照片"]),
    VisualTagSpec("翅膀", "detail", ["背后长着白色天使羽毛翅膀或黑色恶魔翅膀的 cosplay 写真", "羽翼造型写真"]),
    VisualTagSpec("恶魔角", "detail", ["头顶长着魅魔弯曲恶魔角或龙角的二次元 cosplay 写真", "犄角头饰造型"]),
    VisualTagSpec("颈环项圈", "detail", ["脖子上戴着蕾丝颈链皮革项圈铃铛的写真", "choker 锁骨特写人像"]),
    VisualTagSpec("蕾丝手套", "detail", ["双手戴着修长丝缎手套或蕾丝半指手套的写真", "华丽礼服长手套配饰"]),
    VisualTagSpec("油纸伞", "detail", ["手撑古典油纸伞或和风纸伞的人像写真", "打伞户外古风和风照片"]),
    VisualTagSpec("刀剑武器", "detail", ["手持武士刀长剑或巨型兵器的帅气 cosplay 写真", "持剑战斗姿态角色摄影"]),
    VisualTagSpec("枪械道具", "detail", ["手持战术步枪手枪道具的射击游戏角色 cosplay 写真", "持枪战斗少女摄影"]),

    # ==================== 3. 发型与发色 (hair: 12 项) ====================
    VisualTagSpec("银白发", "hair", ["一头银白色灰白色长发的二次元角色 cosplay 写真", "白发苍苍唯美银发少女"]),
    VisualTagSpec("黑长直", "hair", ["一头乌黑柔顺长直发的东方少女写真", "黑色长发披肩清纯人像"]),
    VisualTagSpec("金发", "hair", ["一头耀眼金色黄发假发的二次元角色 cosplay 写真", "金发碧眼少女造型"]),
    VisualTagSpec("粉发", "hair", ["一头甜美樱花粉色头发的二次元 cosplay 写真", "粉色假发少女造型照片"]),
    VisualTagSpec("蓝发", "hair", ["一头天蓝色水蓝色深蓝色头发的二次元 cosplay 写真", "蓝发少女角色照片"]),
    VisualTagSpec("紫发", "hair", ["一头神秘紫色薰衣草色长发的二次元 cosplay 写真", "紫发御姐角色照片"]),
    VisualTagSpec("红发", "hair", ["一头鲜艳红色酒红色橘红色头发的二次元 cosplay 写真", "红发角色造型照片"]),
    VisualTagSpec("双马尾", "hair", ["扎着左右对称高双马尾发型的可爱少女写真", "长双马尾辫子二次元造型"]),
    VisualTagSpec("单马尾", "hair", ["扎着清爽高马尾辫发型的活力少女写真", "束发马尾人像照片"]),
    VisualTagSpec("短发", "hair", ["清爽齐耳短发波波头造型的少女写真", "干练短发假发角色照片"]),
    VisualTagSpec("麻花辫", "hair", ["编着精致麻花辫盘发发辫的少女写真", "双麻花辫邻家或古典发型"]),
    VisualTagSpec("双丸子头", "hair", ["扎着中华风双丸子头包子头发型的可爱少女写真", "俏皮丸子头发型照片"]),

    # ==================== 4. 场景与光影氛围 (scene: 18 项) ====================
    VisualTagSpec("海边沙滩", "scene", ["在蓝色大海沙滩海浪边拍摄的户外人像写真", "海滨礁石海岸线清爽写真"]),
    VisualTagSpec("泳池水景", "scene", ["在清澈蓝色游泳池水边或水中拍摄的写真", "水上泳池夏日清凉摄影"]),
    VisualTagSpec("浴室浴缸", "scene", ["在白色浴缸泡沫淋浴间拍摄的湿身居家写真", "浴室瓷砖水雾私房摄影"]),
    VisualTagSpec("卧室床景", "scene", ["躺在柔软白色床单枕头卧室床上拍摄的私房写真", "温馨床景居家少女摄影"]),
    VisualTagSpec("沙发室内", "scene", ["倚靠在客厅皮质或布艺沙发地毯上的室内人像写真", "精致欧式客厅沙发摄影"]),
    VisualTagSpec("教室校园", "scene", ["在学校课桌椅黑板走廊窗边拍摄的青春校园写真", "日系教室阳光摄影"]),
    VisualTagSpec("和室榻榻米", "scene", ["在日式木质推拉门榻榻米房间拍摄的和风写真", "传统日式室内茶室摄影"]),
    VisualTagSpec("古风庭院", "scene", ["在古典亭台楼阁红墙竹林园林拍摄的古风写真", "中式古建筑外景摄影"]),
    VisualTagSpec("森林草地", "scene", ["在翠绿森林树荫草坪大自然户外拍摄的清新写真", "森系绿植阳光外景摄影"]),
    VisualTagSpec("花海花园", "scene", ["在盛开樱花鲜花丛玫瑰花园中拍摄的唯美写真", "繁花簇拥浪漫外景摄影"]),
    VisualTagSpec("城市街头", "scene", ["在繁华都市街道天桥斑马线户外拍摄的街拍写真", "现代城市建筑外景人像"]),
    VisualTagSpec("废墟工业", "scene", ["在水泥废墟工厂楼梯地下车库拍摄的酷飒写真", "工业废土风外景 cosplay"]),
    VisualTagSpec("影棚纯色", "scene", ["在专业摄影棚纯白纯黑或纯色背景布前拍摄的棚拍写真", "干净纯色背景人像摄影"]),
    VisualTagSpec("逆光夕阳", "scene", ["温暖金色夕阳黄昏逆光发丝发光的唯美人像写真", "落日余晖柔和暖光摄影"]),
    VisualTagSpec("夜景霓虹", "scene", ["夜晚璀璨赛博霓虹灯光色彩迷离的夜景人像写真", "蓝紫霓虹暗夜氛围摄影"]),
    VisualTagSpec("明媚日系", "scene", ["通透明亮高调清新的日系胶片感阳光写真", "自然采光干净柔和人像摄影"]),
    VisualTagSpec("暗调哥特", "scene", ["深沉暗黑哥特烛光神秘阴影氛围的艺术写真", "低调暗色系戏剧光影摄影"]),
    VisualTagSpec("圣诞节日", "scene", ["布置着发光圣诞树礼盒彩灯装饰的温馨节日写真", "新年喜庆灯串室内摄影"]),
]


def classify_image_embeddings(
    image_embeds: np.ndarray,
    tag_prototypes: np.ndarray,
    specs: Sequence[VisualTagSpec] = VISUAL_TAXONOMY,
    top_k: int = 6,
    min_score: float = 0.245,
    relative_margin: float = 0.022,
) -> List[List[Dict[str, object]]]:
    """
    给定 L2 归一化的图像向量矩阵 [B, D] 与标签原型矩阵 [T, D]，
    计算余弦相似度并筛选高置信度且显著高于该图平均背景基线的视觉标签。
    """
    if image_embeds.ndim == 1:
        image_embeds = image_embeds[np.newaxis, :]
    if image_embeds.shape[0] == 0 or tag_prototypes.shape[0] == 0:
        return [[] for _ in range(image_embeds.shape[0])]

    # 余弦相似度矩阵 [B, T]
    sims = np.matmul(image_embeds.astype(np.float32), tag_prototypes.T.astype(np.float32))
    results: List[List[Dict[str, object]]] = []

    limit = max(1, min(int(top_k), len(specs)))
    for row in sims:
        # 自适应动态阈值：既要求绝对余弦相似度 >= min_score，又要求显著高于当前图片的 75% 分位背景噪声
        p75 = float(np.percentile(row, 75))
        effective_min = max(float(min_score), p75 + float(relative_margin))

        ranked_indices = np.argsort(-row)
        tags_for_img: List[Dict[str, object]] = []
        for idx in ranked_indices:
            score = float(row[idx])
            if score < effective_min:
                break
            spec = specs[int(idx)]
            tags_for_img.append(
                {
                    "name": spec.name,
                    "category": spec.category,
                    "score": round(score, 4),
                }
            )
            if len(tags_for_img) >= limit:
                break
        results.append(tags_for_img)

    return results
