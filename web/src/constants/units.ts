// 药品计量单位的固定候选。
//
// 全应用统一用这一个列表：药品档案、用药计划、处方都从下拉里选，
// 不再让用户手输 —— 手输会出现「片」「片剂」「tablet」混用，
// 统计和展示都没法归一。
export interface UnitOption {
  value: string
  label: string
}

export const UNIT_OPTIONS: UnitOption[] = [
  { value: '片', label: '片' },
  { value: '粒', label: '粒' },
  { value: '支', label: '支' },
  { value: '付', label: '付' },
  { value: '袋', label: '袋' },
  { value: '包', label: '包' },
  { value: '瓶', label: '瓶' },
  { value: '盒', label: '盒' },
  { value: '丸', label: '丸' },
  { value: '滴', label: '滴' },
  { value: '喷', label: '喷' },
  { value: '贴', label: '贴' },
  { value: '毫升', label: '毫升 (ml)' },
  { value: '克', label: '克 (g)' },
  { value: '毫克', label: '毫克 (mg)' },
]

/** 默认单位：新建药品 / 新建计划时预选 */
export const DEFAULT_UNIT = '片'
