// A connector's settings, as the stand-in Portal lays out their forms.

import type { ConnectorBody, FormField, FormItem, FormRows } from '../api';

const field = (kind: FormField['kind'], name: string, label: string, more: Partial<FormField> = {}): FormField => ({ kind, name, label, ...more });
const instances = (name: string, product: string, placeholder: string): FormRows => ({
  kind: 'rows', name, title: '实例', add: `+ 添加 ${product} 实例`, rows: [], fields: [
    field('toggle', 'enabled', '启用'), field('text', 'name', '名称'), field('text', 'url', 'URL', { placeholder }),
    field('text', 'username', '邮箱'), field('secret', 'token', 'API Token'),
  ],
});
const regions = ['ap-east-1', 'ap-southeast-1', 'eu-west-1', 'us-east-1'].map((r) => ({ value: r, label: r }));

const awsAccounts = [
  ['cps-dev', '111111111111', 'ap-east-1'], ['cps-sit', '111111111112', 'ap-east-1'], ['cps-uat', '111111111113', 'ap-east-1'], ['cps-prod', '111111111114', 'ap-east-1'],
  ['payments-dev', '222222222221', 'ap-southeast-1'], ['payments-uat', '222222222222', 'ap-southeast-1'], ['payments-prod', '222222222223', 'ap-southeast-1'],
  ['data-dev', '333333333331', 'eu-west-1'], ['data-prod', '333333333332', 'eu-west-1'], ['shared-tools', '444444444441', 'ap-east-1'],
  ['sandbox', '55555', 'us-east-1'],
].map(([name, account_id, region]) => ({
  key: { name }, values: { enabled: true, name, account_id, role: name.endsWith('prod') ? 'ADFS-ReadOnly' : 'ADFS-PowerUser', regions: [region] },
}));

type MockForm = { managed: boolean; mode: 'custom' | 'system'; items: FormItem[]; own: ConnectorBody; group: ConnectorBody };

export const mockForms: Record<string, MockForm> = {
  image_analysis: {
    managed: true, mode: 'custom',
    items: [
      field('toggle', 'image_analysis_enabled', '启用'), field('text', 'image_analysis_ai_platform_username', '用户名'),
      field('secret', 'image_analysis_ai_platform_password', '密码'), field('text', 'image_analysis_ai_platform_usercase', 'Usercase'),
      field('select', 'image_analysis_model', '模型', { options: ['gpt-5.4', 'gpt-6-luna'].map((m) => ({ value: m, label: m })) }),
      { kind: 'note', label: '这个 AI Platform 账号只用于图片分析；模型提供方连接器用它自己的账号。' },
    ],
    own: { values: { image_analysis_enabled: true, image_analysis_ai_platform_username: 'demo', image_analysis_ai_platform_password: 'made-up-ai-platform-password', image_analysis_ai_platform_usercase: 'efp-demo', image_analysis_model: 'gpt-5.4' }, rows: {} },
    group: { values: {}, rows: {} },
  },
  jira: {
    managed: true, mode: 'custom', items: [field('toggle', 'jira_enabled', '启用'), instances('jira', 'Jira', 'https://yourcompany.atlassian.net')],
    own: { values: { jira_enabled: true }, rows: { jira: [{ key: { name: 'main', url: 'https://jira.demo.example' }, values: { enabled: true, name: 'main', url: 'https://jira.demo.example', username: 'demo@demo.example', token: 'made-up-jira-token' } }] } },
    group: { values: {}, rows: {} },
  },
  confluence: {
    managed: true, mode: 'system', items: [field('toggle', 'confluence_enabled', '启用'), instances('confluence', 'Confluence', 'https://yourcompany.atlassian.net/wiki')],
    own: { values: {}, rows: {} },
    group: { values: { confluence_enabled: true }, rows: { confluence: [{ key: { name: 'wiki', url: 'https://wiki.demo.example' }, values: { enabled: true, name: 'wiki', url: 'https://wiki.demo.example', username: '', token: 'made-up-confluence-token' } }] } },
  },
  aws: {
    managed: true, mode: 'custom',
    items: [
      field('toggle', 'aws_enabled', '启用'), field('text', 'aws_username', '用户名'), field('secret', 'aws_password', '密码'),
      field('select', 'aws_default_region', '默认区域', { options: [{ value: '', label: '不设置' }, ...regions] }),
      { kind: 'rows', name: 'aws_accounts', title: '账号', add: '+ 添加 AWS 账号', rows: [], fields: [
        field('toggle', 'enabled', '启用'), field('text', 'name', '账号名称，例如 cps-dev'), field('text', 'account_id', '12 位 AWS 账号 ID'),
        field('text', 'role', 'IAM 角色，例如 ADFS-ReadOnly'), field('multiselect', 'regions', '区域', { options: regions }),
      ] },
      { kind: 'note', label: '通过私有端点访问的集群，每行一个；账号是上面某一行的名称。' },
      { kind: 'rows', name: 'aws_eks_clusters', title: 'EKS 集群', add: '+ 添加 EKS 集群', rows: [], fields: [
        field('toggle', 'enabled', '启用'), field('select', 'account', '账号', { options: [{ value: '', label: '选择账号' }], choices_from: 'aws_accounts' }),
        field('text', 'cluster', 'EKS 集群名称'),
      ] },
    ],
    // Many accounts, as a platform team has them: the list gets a box that narrows it.
    own: {
      values: { aws_enabled: true, aws_username: 'demo.member', aws_password: 'made-up-aws-password', aws_default_region: 'ap-east-1' },
      rows: { aws_accounts: awsAccounts, aws_eks_clusters: [] },
    },
    group: { values: {}, rows: {} },
  },
};
