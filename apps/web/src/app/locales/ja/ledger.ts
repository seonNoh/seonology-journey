import type * as ko from '../ko/ledger'

export const ledger: typeof ko.ledger = {
  expense: {
    title: '支出',
    add: '支出を追加',
    added: '支出を追加しました。',
    empty: '支出がありません',
    error: '店名と 0 より大きい金額を入力してください。',
    category: '分類',
    merchant: '店名・項目',
    amount: '金額',
    currency: '通貨',
    method: '支払い方法',
    spent: '支払い時刻',
    cat: {
      meal: '食事',
      transport: '交通',
      lodging: '宿泊',
      shopping: '買い物',
      etc: 'その他',
    },
    methods: {
      card: 'カード',
      cash: '現金',
      ic: 'IC カード',
    },
    deleted: '支出を削除しました。',
  },
}
