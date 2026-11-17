\\大小写一个字符一个字符
void daxiaoxie(char n){
    if (n>='A' && n<='Z'){
        n= n +32;    
        return n
    }
    else(n>='a' && n<='z'){
        return n
    }
}
\\是否是字符判断
int shizifu(int n){
    if ((n>='A' && n<='Z')||(n >='a' && n<= 'z')){
        return 1;
    }
    return 0;
}
\\链表建立
typedef struct Node{
    char word[100];
    int count;
    struct Node *next;
} Node;
\\查找是否有相同字符串
int totalworlds = 0;
int buchongfudanci = 0;

void lianbiaochazhao(Node **head, char str[])\\**head指向结点指针的指针
{
    Node*p = *head \\创建新的指针p指向头指针
    totalwords++;
    while (p!=NULL)
    {
        if (strcmp(p->word, str)==0)\\字符比较是否相同{
            p->count++;
            return;
        }
        p = p->next;
    }
    Node *newNode = malloc(sizeof(Node));\\申请内存
    strcpy(newNode->word, str);
    newNode->count=1;
    newNode->next = *head;\\插入链表
    *head = newNode;
    buchongfudanci++;
}